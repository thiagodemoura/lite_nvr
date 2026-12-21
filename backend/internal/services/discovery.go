package services

// Camera discovery on the local network:
//   1. WS-Discovery (ONVIF multicast) and a subnet scan on the RTSP port;
//   2. an ONVIF query (GetProfiles/GetStreamUri) with username and password;
//   3. known URL templates (Intelbras, Hikvision...) as a fallback;
//   4. testing a URL by grabbing a frame with FFmpeg.

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"litenvr/internal/models"
	"net"
	"net/http"
	"net/url"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type FoundDevice struct {
	IP         string `json:"ip"`
	Ports      []int  `json:"ports"`
	ONVIF      string `json:"onvif,omitempty"` // address of the ONVIF service
	Name       string `json:"name,omitempty"`
	Model      string `json:"model,omitempty"`
	Configured string `json:"configured,omitempty"` // camera name, if it already exists
}

// defaultSubnet suggests the machine's /24 subnet (prefers 192.168.x.x).
func DefaultSubnet() string {
	var best string
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		ipn, ok := a.(*net.IPNet)
		if !ok || ipn.IP.To4() == nil || ipn.IP.IsLoopback() || !ipn.IP.IsPrivate() {
			continue
		}
		ip := ipn.IP.To4()
		cidr := fmt.Sprintf("%d.%d.%d.0/24", ip[0], ip[1], ip[2])
		if ip[0] == 192 {
			return cidr
		}
		if best == "" {
			best = cidr
		}
	}
	return best
}

func hostsOf(cidr string) ([]net.IP, error) {
	_, ipn, err := net.ParseCIDR(strings.TrimSpace(cidr))
	if err != nil || ipn.IP.To4() == nil {
		return nil, errors.New("sub-rede inválida; use algo como 192.168.1.0/24")
	}
	ones, bits := ipn.Mask.Size()
	if bits-ones > 10 {
		return nil, errors.New("sub-rede grande demais (máximo /22, 1024 endereços)")
	}
	base := binary.BigEndian.Uint32(ipn.IP.To4())
	n := uint32(1) << uint(bits-ones)
	var out []net.IP
	for i := uint32(1); i < n-1 || (n <= 2 && i < n); i++ {
		ip := make(net.IP, 4)
		binary.BigEndian.PutUint32(ip, base+i)
		out = append(out, ip)
	}
	return out, nil
}

// Discover combines WS-Discovery and the TCP scan of the subnet.
func Discover(ctx context.Context, subnet string) ([]FoundDevice, error) {
	hosts, err := hostsOf(subnet)
	if err != nil {
		return nil, err
	}
	found := map[string]*FoundDevice{}
	var mu sync.Mutex
	get := func(ip string) *FoundDevice {
		if found[ip] == nil {
			found[ip] = &FoundDevice{IP: ip, Ports: []int{}}
		}
		return found[ip]
	}

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for _, d := range wsDiscover(ctx, 3*time.Second) {
			mu.Lock()
			f := get(d.IP)
			f.ONVIF, f.Name, f.Model = d.ONVIF, d.Name, d.Model
			mu.Unlock()
		}
	}()

	jobs := make(chan string)
	for w := 0; w < 128; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var d net.Dialer
			for ip := range jobs {
				for _, port := range []int{554, 8554} {
					cctx, cancel := context.WithTimeout(ctx, 600*time.Millisecond)
					conn, err := d.DialContext(cctx, "tcp", net.JoinHostPort(ip, strconv.Itoa(port)))
					cancel()
					if err == nil {
						conn.Close()
						mu.Lock()
						f := get(ip)
						f.Ports = append(f.Ports, port)
						mu.Unlock()
					}
				}
			}
		}()
	}
	for _, h := range hosts {
		select {
		case jobs <- h.String():
		case <-ctx.Done():
		}
	}
	close(jobs)
	wg.Wait()

	out := make([]FoundDevice, 0, len(found))
	for _, f := range found {
		out = append(out, *f)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := net.ParseIP(out[i].IP).To4(), net.ParseIP(out[j].IP).To4()
		return a != nil && b != nil && binary.BigEndian.Uint32(a) < binary.BigEndian.Uint32(b)
	})
	return out, nil
}

// ---------- WS-Discovery ----------

var (
	xaddrRe = regexp.MustCompile(`<(?:\w+:)?XAddrs>([^<]+)<`)
	scopeRe = regexp.MustCompile(`<(?:\w+:)?Scopes[^>]*>([^<]+)<`)
)

func uuid4() string {
	b := make([]byte, 16)
	rand.Read(b)
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

func wsDiscover(ctx context.Context, wait time.Duration) []FoundDevice {
	conn, err := net.ListenPacket("udp4", ":0")
	if err != nil {
		return nil
	}
	defer conn.Close()
	probe := `<?xml version="1.0" encoding="UTF-8"?>
<e:Envelope xmlns:e="http://www.w3.org/2003/05/soap-envelope" xmlns:w="http://schemas.xmlsoap.org/ws/2004/08/addressing" xmlns:d="http://schemas.xmlsoap.org/ws/2005/04/discovery" xmlns:dn="http://www.onvif.org/ver10/network/wsdl">
<e:Header><w:MessageID>uuid:` + uuid4() + `</w:MessageID><w:To e:mustUnderstand="true">urn:schemas-xmlsoap-org:ws:2005:04:discovery</w:To><w:Action e:mustUnderstand="true">http://schemas.xmlsoap.org/ws/2005/04/discovery/Probe</w:Action></e:Header>
<e:Body><d:Probe><d:Types>dn:NetworkVideoTransmitter</d:Types></d:Probe></e:Body></e:Envelope>`
	dst := &net.UDPAddr{IP: net.IPv4(239, 255, 255, 250), Port: 3702}
	for i := 0; i < 2; i++ { // UDP can lose packets: send twice
		conn.WriteTo([]byte(probe), dst)
	}
	deadline := time.Now().Add(wait)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	conn.SetReadDeadline(deadline)
	var out []FoundDevice
	seen := map[string]bool{}
	buf := make([]byte, 64<<10)
	for {
		n, addr, err := conn.ReadFrom(buf)
		if err != nil {
			return out
		}
		msg := string(buf[:n])
		ua, _ := addr.(*net.UDPAddr)
		if ua == nil || seen[ua.IP.String()] {
			continue
		}
		seen[ua.IP.String()] = true
		d := FoundDevice{IP: ua.IP.String()}
		if m := xaddrRe.FindStringSubmatch(msg); m != nil {
			for _, x := range strings.Fields(m[1]) { // prefers the IPv4 address that answered
				if strings.Contains(x, d.IP) || d.ONVIF == "" {
					d.ONVIF = x
				}
			}
		}
		if m := scopeRe.FindStringSubmatch(msg); m != nil {
			for _, s := range strings.Fields(m[1]) {
				v, _ := url.PathUnescape(s[strings.LastIndex(s, "/")+1:])
				switch {
				case strings.Contains(s, "/name/"):
					d.Name = v
				case strings.Contains(s, "/hardware/"):
					d.Model = v
				}
			}
		}
		out = append(out, d)
	}
}

// ---------- ONVIF ----------

type StreamCandidate struct {
	Label  string `json:"label"`
	URL    string `json:"url"`
	Source string `json:"source"` // onvif | model
	Width  int    `json:"width,omitempty"`
	Height int    `json:"height,omitempty"`
	Codec  string `json:"codec,omitempty"`
}

type StreamsResult struct {
	Manufacturer string            `json:"manufacturer,omitempty"`
	Model        string            `json:"model,omitempty"`
	ONVIFError   string            `json:"onvif_error,omitempty"`
	Streams      []StreamCandidate `json:"streams"`
}

func wsseHeader(user, pass string) string {
	if user == "" {
		return ""
	}
	nonce := make([]byte, 16)
	rand.Read(nonce)
	created := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	h := sha1.New()
	h.Write(nonce)
	h.Write([]byte(created))
	h.Write([]byte(pass))
	esc := func(s string) string { var b bytes.Buffer; xml.EscapeText(&b, []byte(s)); return b.String() }
	return `<s:Header><Security s:mustUnderstand="1" xmlns="http://docs.oasis-open.org/wss/2004/01/oasis-200401-wss-wssecurity-secext-1.0.xsd"><UsernameToken>` +
		`<Username>` + esc(user) + `</Username>` +
		`<Password Type="http://docs.oasis-open.org/wss/2004/01/oasis-200401-wss-username-token-profile-1.0#PasswordDigest">` + base64.StdEncoding.EncodeToString(h.Sum(nil)) + `</Password>` +
		`<Nonce EncodingType="http://docs.oasis-open.org/wss/2004/01/oasis-200401-wss-soap-message-security-1.0#Base64Binary">` + base64.StdEncoding.EncodeToString(nonce) + `</Nonce>` +
		`<Created xmlns="http://docs.oasis-open.org/wss/2004/01/oasis-200401-wss-wssecurity-utility-1.0.xsd">` + created + `</Created>` +
		`</UsernameToken></Security></s:Header>`
}

func soapCall(ctx context.Context, endpoint, user, pass, body string, out any) error {
	env := `<?xml version="1.0" encoding="UTF-8"?><s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope">` +
		wsseHeader(user, pass) + `<s:Body>` + body + `</s:Body></s:Envelope>`
	cctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(cctx, http.MethodPost, endpoint, strings.NewReader(env))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/soap+xml; charset=utf-8")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("sem resposta ONVIF: %v", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if resp.StatusCode == 401 || bytes.Contains(raw, []byte("NotAuthorized")) {
		return errors.New("usuário ou senha incorretos (ou horário da câmera muito diferente)")
	}
	if resp.StatusCode != 200 {
		return fmt.Errorf("ONVIF respondeu HTTP %d", resp.StatusCode)
	}
	return xml.Unmarshal(raw, out)
}

type onvifProfiles struct {
	Profiles []struct {
		Token string `xml:"token,attr"`
		Name  string `xml:"Name"`
		Video struct {
			Encoding   string `xml:"Encoding"`
			Resolution struct {
				Width  int `xml:"Width"`
				Height int `xml:"Height"`
			} `xml:"Resolution"`
		} `xml:"VideoEncoderConfiguration"`
	} `xml:"Body>GetProfilesResponse>Profiles"`
}

func withCreds(raw, user, pass string) string {
	if user == "" && pass == "" {
		return raw
	}
	i := strings.Index(raw, "://")
	if i < 0 {
		return raw
	}
	// builds it by hand so the rest of the URL is not rewritten (url.Parse mangles paths with "?" and "&")
	return raw[:i+3] + url.UserPassword(user, pass).String() + "@" + raw[i+3:]
}

func urlUnescape(s string) (string, error) { return url.PathUnescape(s) }

func onvifStreams(ctx context.Context, deviceURL, user, pass string) (*StreamsResult, error) {
	res := &StreamsResult{}
	var info struct {
		Manufacturer string `xml:"Body>GetDeviceInformationResponse>Manufacturer"`
		Model        string `xml:"Body>GetDeviceInformationResponse>Model"`
	}
	if err := soapCall(ctx, deviceURL, user, pass, `<GetDeviceInformation xmlns="http://www.onvif.org/ver10/device/wsdl"/>`, &info); err != nil {
		return nil, err
	}
	res.Manufacturer, res.Model = info.Manufacturer, info.Model

	mediaURL := deviceURL
	var caps struct {
		Media string `xml:"Body>GetCapabilitiesResponse>Capabilities>Media>XAddr"`
	}
	if soapCall(ctx, deviceURL, user, pass, `<GetCapabilities xmlns="http://www.onvif.org/ver10/device/wsdl"><Category>Media</Category></GetCapabilities>`, &caps) == nil && caps.Media != "" {
		mediaURL = caps.Media
	}
	var profs onvifProfiles
	if err := soapCall(ctx, mediaURL, user, pass, `<GetProfiles xmlns="http://www.onvif.org/ver10/media/wsdl"/>`, &profs); err != nil {
		return nil, err
	}
	for _, p := range profs.Profiles {
		var su struct {
			URI string `xml:"Body>GetStreamUriResponse>MediaUri>Uri"`
		}
		body := `<GetStreamUri xmlns="http://www.onvif.org/ver10/media/wsdl"><StreamSetup>` +
			`<Stream xmlns="http://www.onvif.org/ver10/schema">RTP-Unicast</Stream>` +
			`<Transport xmlns="http://www.onvif.org/ver10/schema"><Protocol>RTSP</Protocol></Transport>` +
			`</StreamSetup><ProfileToken>` + p.Token + `</ProfileToken></GetStreamUri>`
		if soapCall(ctx, mediaURL, user, pass, body, &su) != nil || su.URI == "" {
			continue
		}
		label := p.Name
		if label == "" {
			label = p.Token
		}
		res.Streams = append(res.Streams, StreamCandidate{Label: label, URL: withCreds(strings.TrimSpace(su.URI), user, pass),
			Source: "onvif", Width: p.Video.Resolution.Width, Height: p.Video.Resolution.Height, Codec: p.Video.Encoding})
	}
	if len(res.Streams) == 0 {
		return res, errors.New("a câmera respondeu, mas não informou fluxos de vídeo")
	}
	return res, nil
}

// known URL templates, used when ONVIF does not answer
var urlTemplates = []struct{ Label, Path string }{
	{"Intelbras iM / Dahua — principal", ":554/cam/realmonitor?channel=1&subtype=0"},
	{"Intelbras iM / Dahua — secundário", ":554/cam/realmonitor?channel=1&subtype=1"},
	{"Intelbras Mibo iC3 (antiga)", "/live/mpeg4"},
	{"Intelbras Mibo (H.264)", "/live/h264"},
	{"Hikvision — principal", ":554/Streaming/Channels/101"},
	{"Hikvision — secundário", ":554/Streaming/Channels/102"},
	{"Reolink — principal", ":554/h264Preview_01_main"},
	{"Reolink — secundário", ":554/h264Preview_01_sub"},
	{"TP-Link Tapo — principal", ":554/stream1"},
	{"TP-Link Tapo — secundário", ":554/stream2"},
}

func FindStreams(ctx context.Context, ip, onvifURL, user, pass string) *StreamsResult {
	if onvifURL == "" {
		onvifURL = "http://" + ip + "/onvif/device_service"
	}
	res, err := onvifStreams(ctx, onvifURL, user, pass)
	if res == nil {
		res = &StreamsResult{}
	}
	if err != nil {
		res.ONVIFError = err.Error()
	}
	creds := ""
	if user != "" {
		creds = url.UserPassword(user, pass).String() + "@"
	}
	for _, t := range urlTemplates {
		res.Streams = append(res.Streams, StreamCandidate{Label: t.Label, URL: "rtsp://" + creds + ip + t.Path, Source: "model"})
	}
	return res
}

// ---------- URL test ----------

type TestResult struct {
	OK     bool   `json:"ok"`
	Error  string `json:"error,omitempty"`
	Codec  string `json:"codec,omitempty"`
	Width  int    `json:"width,omitempty"`
	Height int    `json:"height,omitempty"`
	Image  string `json:"image,omitempty"` // data:image/jpeg;base64,...
}

var (
	streamRe = regexp.MustCompile(`Stream #\d+:\d+[^:]*: Video: (\w+)[^\n]*?, (\d{2,5})x(\d{2,5})`)
	testSem  = make(chan struct{}, 4)
)

func TestStream(ctx context.Context, ffmpeg, rawURL string) TestResult {
	if !models.ValidURL(rawURL) {
		return TestResult{Error: "URL deve começar com rtsp://, http:// ou similar"}
	}
	testSem <- struct{}{}
	defer func() { <-testSem }()
	cctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	args := []string{"-hide_banner", "-nostdin", "-loglevel", "info"}
	if strings.HasPrefix(rawURL, "rtsp") {
		args = append(args, "-rtsp_transport", "tcp", "-timeout", "8000000")
	}
	args = append(args, "-i", rawURL, "-frames:v", "1", "-vf", "scale=480:-2", "-q:v", "5", "-f", "image2", "-c:v", "mjpeg", "pipe:1")
	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(cctx, ffmpeg, args...)
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	res := TestResult{}
	if m := streamRe.FindStringSubmatch(stderr.String()); m != nil {
		res.Codec = m[1]
		res.Width, _ = strconv.Atoi(m[2])
		res.Height, _ = strconv.Atoi(m[3])
	}
	if err == nil && stdout.Len() > 0 {
		res.OK = true
		res.Image = "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(stdout.Bytes())
		return res
	}
	switch {
	case cctx.Err() != nil:
		res.Error = "tempo esgotado (15 s) sem receber vídeo"
	case strings.Contains(stderr.String(), "401"):
		res.Error = "usuário ou senha incorretos"
	case strings.Contains(stderr.String(), "404"):
		res.Error = "caminho não existe nesta câmera"
	default:
		lines := strings.Split(strings.TrimSpace(stderr.String()), "\n")
		res.Error = redact(lines[len(lines)-1])
	}
	return res
}

// hostOf extracts the IP from a camera URL (to mark the ones already configured).
func HostOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return u.Hostname()
}
