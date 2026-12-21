package services

// A minimal MQTT 3.1.1 client (QoS 0) and the Home Assistant integration through
// MQTT discovery. The entities it creates mimic Agent DVR's: alarm panel,
// camera, on/off, recording, detection, alerts and photo.

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"litenvr/internal/config"
	"log"
	"net"
	"os"
	"strings"
	"sync"
	"time"
)

var errNotConnected = errors.New("mqtt desconectado")

type mqttClient struct {
	mu   sync.Mutex
	conn net.Conn
}

func mqttStr(s string) []byte { return append([]byte{byte(len(s) >> 8), byte(len(s))}, s...) }

func mqttLen(n int) []byte {
	var out []byte
	for {
		b := byte(n % 128)
		n /= 128
		if n > 0 {
			b |= 0x80
		}
		out = append(out, b)
		if n == 0 {
			return out
		}
	}
}

func mqttPacket(kind byte, body []byte) []byte {
	return append(append([]byte{kind}, mqttLen(len(body))...), body...)
}

func mqttDial(cfg *config.MQTTConfig, clientID, willTopic string) (net.Conn, error) {
	conn, err := net.DialTimeout("tcp", cfg.Host, 5*time.Second)
	if err != nil {
		return nil, err
	}
	flags := byte(0x02 | 0x04 | 0x20) // clean session + retained "will"
	payload := append(mqttStr(clientID), mqttStr(willTopic)...)
	payload = append(payload, mqttStr("offline")...)
	if cfg.User != "" {
		flags |= 0x80
		payload = append(payload, mqttStr(cfg.User)...)
		if cfg.Password != "" {
			flags |= 0x40
			payload = append(payload, mqttStr(cfg.Password)...)
		}
	}
	vh := append(mqttStr("MQTT"), 4, flags, 0, 60) // level 4 = 3.1.1, keepalive 60 s
	conn.SetDeadline(time.Now().Add(10 * time.Second))
	if _, err := conn.Write(mqttPacket(0x10, append(vh, payload...))); err != nil {
		conn.Close()
		return nil, err
	}
	ack := make([]byte, 4)
	if _, err := io.ReadFull(conn, ack); err != nil {
		conn.Close()
		return nil, fmt.Errorf("sem resposta do broker: %w", err)
	}
	if ack[0] != 0x20 || ack[3] != 0 {
		conn.Close()
		msgs := map[byte]string{1: "versão recusada", 2: "client id recusado", 3: "broker indisponível", 4: "usuário ou senha errados", 5: "não autorizado"}
		return nil, fmt.Errorf("broker recusou a conexão: %s", msgs[ack[3]])
	}
	conn.SetDeadline(time.Time{})
	return conn, nil
}

func (m *mqttClient) publish(topic string, payload []byte, retain bool) error {
	kind := byte(0x30)
	if retain {
		kind |= 0x01
	}
	return m.write(mqttPacket(kind, append(mqttStr(topic), payload...)))
}

func (m *mqttClient) subscribe(id uint16, topics ...string) error {
	body := []byte{byte(id >> 8), byte(id)}
	for _, t := range topics {
		body = append(append(body, mqttStr(t)...), 0) // QoS 0
	}
	return m.write(mqttPacket(0x82, body))
}

func (m *mqttClient) write(p []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.conn == nil {
		return errNotConnected
	}
	m.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	if _, err := m.conn.Write(p); err != nil {
		m.conn.Close()
		m.conn = nil
		return err
	}
	return nil
}

// ---------- Home Assistant ----------

type HA struct {
	cfg   *config.MQTTConfig
	alarm *Alarm
	reg   *Registry
	cli   mqttClient

	snapMu   sync.Mutex
	lastSnap map[string]time.Time
}

// NewHA builds the Home Assistant bridge; call Attach before Run.
func NewHA(cfg *config.MQTTConfig, alarm *Alarm) *HA {
	return &HA{cfg: cfg, alarm: alarm, lastSnap: map[string]time.Time{}}
}

// Attach connects the bridge to the registry (new and removed cameras are announced)
// and to the alarm (state changes are published).
func (h *HA) Attach(reg *Registry) {
	h.reg = reg
	h.alarm.reg = reg
	h.alarm.onChange = h.publishAlarm
	reg.OnAdd = h.announceCamera
	reg.OnRemove = h.removeCamera
}

func (h *HA) topic(parts ...string) string { return h.cfg.Prefix + "/" + strings.Join(parts, "/") }

func (h *HA) Run(ctx context.Context) {
	host, _ := os.Hostname()
	clientID := "litenvr-" + host
	backoff := 2 * time.Second
	go h.snapshotLoop(ctx)
	for ctx.Err() == nil {
		conn, err := mqttDial(h.cfg, clientID, h.topic("status"))
		if err != nil {
			log.Printf("[mqtt] %v; tentando de novo em %s", err, backoff)
			select {
			case <-ctx.Done():
				return
			case <-time.After(backoff):
			}
			if backoff *= 2; backoff > time.Minute {
				backoff = time.Minute
			}
			continue
		}
		backoff = 2 * time.Second
		log.Printf("[mqtt] conectado a %s", h.cfg.Host)
		h.cli.mu.Lock()
		h.cli.conn = conn
		h.cli.mu.Unlock()
		h.cli.subscribe(1, h.topic("+", "set", "+"), h.topic("alarm", "set"))
		h.announce()
		h.serve(ctx, conn)
		h.cli.mu.Lock()
		if h.cli.conn == conn {
			h.cli.conn = nil
		}
		h.cli.mu.Unlock()
		conn.Close()
		if ctx.Err() == nil {
			log.Print("[mqtt] conexão perdida")
		}
	}
}

// serve reads the incoming commands and keeps the connection alive (PINGREQ every 30 s).
func (h *HA) serve(ctx context.Context, conn net.Conn) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		r := bufio.NewReader(conn)
		for {
			conn.SetReadDeadline(time.Now().Add(90 * time.Second))
			hdr, err := r.ReadByte()
			if err != nil {
				return
			}
			n, mul := 0, 1
			for i := 0; i < 4; i++ {
				b, err := r.ReadByte()
				if err != nil {
					return
				}
				n += int(b&0x7F) * mul
				mul *= 128
				if b&0x80 == 0 {
					break
				}
			}
			if n > 1<<20 {
				return
			}
			body := make([]byte, n)
			if _, err := io.ReadFull(r, body); err != nil {
				return
			}
			if hdr>>4 == 3 && len(body) >= 2 { // PUBLISH coming from the broker
				tl := int(body[0])<<8 | int(body[1])
				if 2+tl > len(body) {
					continue
				}
				topic, rest := string(body[2:2+tl]), body[2+tl:]
				if qos := (hdr >> 1) & 3; qos > 0 && len(rest) >= 2 {
					id := rest[:2]
					rest = rest[2:]
					if qos == 1 {
						h.cli.write(append([]byte{0x40, 2}, id...)) // PUBACK
					}
				}
				go h.handleCommand(topic, strings.TrimSpace(string(rest)))
			}
		}
	}()
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			h.cli.publish(h.topic("status"), []byte("offline"), true)
			h.cli.write([]byte{0xE0, 0}) // DISCONNECT
			return
		case <-done:
			return
		case <-t.C:
			if h.cli.write([]byte{0xC0, 0}) != nil {
				return
			}
		}
	}
}

var flagNames = map[string]bool{"enabled": true, "record": true, "motion_detection": true, "alerts": true}

func (h *HA) handleCommand(topic, payload string) {
	parts := strings.Split(strings.TrimPrefix(topic, h.cfg.Prefix+"/"), "/")
	if len(parts) == 2 && parts[0] == "alarm" && parts[1] == "set" {
		if err := h.alarm.Command(payload); err != nil {
			log.Printf("[mqtt] %v", err)
		}
		return
	}
	if len(parts) != 3 || parts[1] != "set" {
		return
	}
	c := h.reg.Get(parts[0])
	if c == nil {
		return
	}
	switch {
	case parts[2] == "snapshot":
		if _, err := c.SaveSnapshot(); err == nil {
			h.sendSnapshot(c)
		} else {
			log.Printf("[mqtt] %v", err)
		}
	case flagNames[parts[2]]:
		on := strings.EqualFold(payload, "ON")
		if !on && !strings.EqualFold(payload, "OFF") {
			log.Printf("[mqtt] valor inválido para %s: %q", topic, payload)
			return
		}
		c.SetFlag(parts[2], on)
	}
}

func onOff(b bool) []byte {
	if b {
		return []byte("ON")
	}
	return []byte("OFF")
}

func (h *HA) announce() {
	dp := h.cfg.DiscoveryPrefix
	pub := func(topic string, body map[string]any) {
		b, _ := json.Marshal(body)
		h.cli.publish(topic, b, true)
	}
	h.cli.publish(h.topic("status"), []byte("online"), true)
	avail := []map[string]string{{"topic": h.topic("status")}}

	// The central device, with the alarm panel.
	hub := map[string]any{"identifiers": []string{"litenvr"}, "name": "LiteNVR", "manufacturer": "LiteNVR", "model": "DVR virtual"}
	pub(dp+"/alarm_control_panel/litenvr/config", map[string]any{
		"name": "Alarme", "unique_id": "litenvr_alarm", "device": hub, "availability": avail,
		"state_topic": h.topic("alarm", "state"), "command_topic": h.topic("alarm", "set"),
		"supported_features": []string{"arm_away", "arm_home"},
		"code_arm_required":  false, "code_disarm_required": false,
	})

	for _, c := range h.reg.All() {
		h.announceCamera(c)
	}
	h.publishAlarm(h.alarm.State())
}

var camEntities = []string{"camera/%s", "switch/%s_enabled", "switch/%s_record", "switch/%s_motion_detection",
	"switch/%s_alerts", "binary_sensor/%s_motion", "binary_sensor/%s_recording", "binary_sensor/%s_online", "button/%s_snapshot"}

// announceCamera creates (or updates) a camera's entities in Home Assistant.
func (h *HA) announceCamera(c *Camera) {
	dp := h.cfg.DiscoveryPrefix
	pub := func(topic string, body map[string]any) {
		b, _ := json.Marshal(body)
		h.cli.publish(topic, b, true)
	}
	avail := []map[string]string{{"topic": h.topic("status")}}
	id := "litenvr_" + c.cfg.Name
	dev := map[string]any{"identifiers": []string{id}, "name": c.cfg.Title, "manufacturer": "LiteNVR",
		"model": "Câmera RTSP", "via_device": "litenvr"}
	st := func(s string) string { return h.topic(c.cfg.Name, s) }
	sw := func(key, name, icon string) {
		pub(dp+"/switch/"+id+"_"+key+"/config", map[string]any{
			"name": name, "unique_id": id + "_" + key, "icon": icon, "device": dev, "availability": avail,
			"state_topic": st(key), "command_topic": h.topic(c.cfg.Name, "set", key)})
	}
	bs := func(key, name, class string, extra map[string]any) {
		body := map[string]any{"name": name, "unique_id": id + "_" + key, "device_class": class,
			"device": dev, "availability": avail, "state_topic": st(key)}
		for k, v := range extra {
			body[k] = v
		}
		pub(dp+"/binary_sensor/"+id+"_"+key+"/config", body)
	}
	pub(dp+"/camera/"+id+"/config", map[string]any{
		"name": nil, "unique_id": id + "_camera", "device": dev, "availability": avail,
		"topic": st("snapshot")})
	sw("enabled", "Ligada", "mdi:cctv")
	sw("record", "Gravação", "mdi:record-rec")
	sw("motion_detection", "Detecção de movimento", "mdi:motion-sensor")
	sw("alerts", "Alertas", "mdi:bell-ring")
	bs("motion", "Movimento", "motion", nil)
	bs("recording", "Gravando", "running", nil)
	bs("online", "Conectada", "connectivity", map[string]any{"entity_category": "diagnostic"})
	pub(dp+"/button/"+id+"_snapshot/config", map[string]any{
		"name": "Tirar foto", "unique_id": id + "_snapshot_btn", "icon": "mdi:camera",
		"device": dev, "availability": avail, "command_topic": h.topic(c.cfg.Name, "set", "snapshot")})
	h.OnChanged(c)
	h.sendSnapshot(c)
}

// removeCamera deletes the camera's entities in Home Assistant (an empty retained config).
func (h *HA) removeCamera(name string) {
	id := "litenvr_" + name
	for _, e := range camEntities {
		h.cli.publish(h.cfg.DiscoveryPrefix+"/"+fmt.Sprintf(e, id)+"/config", nil, true)
	}
	for _, k := range []string{"enabled", "record", "motion_detection", "alerts", "motion", "recording", "online"} {
		h.cli.publish(h.topic(name, k), nil, true)
	}
}

// onChanged publishes a camera's current state (retained topics).
func (h *HA) OnChanged(c *Camera) {
	s := c.Status()
	for k, v := range map[string]bool{"enabled": s.Enabled, "record": s.RecordEnabled,
		"motion_detection": s.MotionEnabled, "alerts": s.AlertsEnabled, "motion": s.Motion,
		"recording": s.Recording, "online": s.Online} {
		h.cli.publish(h.topic(c.cfg.Name, k), onOff(v), true)
	}
	if s.Motion {
		h.snapMu.Lock()
		last := h.lastSnap[c.cfg.Name]
		h.snapMu.Unlock()
		if time.Since(last) > 2*time.Second {
			h.sendSnapshot(c)
		}
	}
}

func (h *HA) publishAlarm(state string) {
	h.cli.publish(h.topic("alarm", "state"), []byte(state), true)
}

func (h *HA) sendSnapshot(c *Camera) {
	img := c.Snapshot()
	if img == nil {
		return
	}
	if h.cli.publish(h.topic(c.cfg.Name, "snapshot"), img, false) == nil {
		h.snapMu.Lock()
		h.lastSnap[c.cfg.Name] = time.Now()
		h.snapMu.Unlock()
	}
}

// snapshotLoop refreshes the image in Home Assistant: every 5 s with motion, every 60 s without.
func (h *HA) snapshotLoop(ctx context.Context) {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		for _, c := range h.reg.All() {
			every := 60 * time.Second
			if c.Status().Motion {
				every = 5 * time.Second
			}
			h.snapMu.Lock()
			last := h.lastSnap[c.cfg.Name]
			h.snapMu.Unlock()
			if time.Since(last) >= every {
				h.sendSnapshot(c)
			}
		}
	}
}
