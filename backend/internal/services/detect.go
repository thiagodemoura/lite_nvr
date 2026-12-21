package services

// While a motion event lasts, live frames go to the detector service until something
// wanted is found. The verdict is stored on the event; the cleaner reads it.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"litenvr/internal/models"
	"log"
	"mime/multipart"
	"net/http"
	"strings"
	"time"
)

const (
	detectInterval  = 2 * time.Second
	detectMaxFrames = 10
	detectMaxAge    = 3 * time.Second // older than this, the stream is stalled
)

type Detector interface {
	Detect(ctx context.Context, jpeg []byte) ([]models.Prediction, error)
}

type httpDetector struct {
	url    string
	client *http.Client
}

// NewHTTPDetector talks to a service with POST <url>/v1/vision/detection (multipart "image").
func NewHTTPDetector(url string, timeout time.Duration) Detector {
	return &httpDetector{url: strings.TrimRight(url, "/") + "/v1/vision/detection", client: &http.Client{Timeout: timeout}}
}

func (d *httpDetector) Detect(ctx context.Context, jpeg []byte) ([]models.Prediction, error) {
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	part, err := w.CreateFormFile("image", "frame.jpg")
	if err != nil {
		return nil, err
	}
	part.Write(jpeg)
	w.Close()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, d.url, &body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", w.FormDataContentType())
	res, err := d.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("detector respondeu %s", res.Status)
	}
	var out struct {
		Success     bool                `json:"success"`
		Predictions []models.Prediction `json:"predictions"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&out); err != nil {
		return nil, err
	}
	if !out.Success {
		return nil, errors.New("detector informou falha")
	}
	return out.Predictions, nil
}

// detection is the classification of one motion event.
type detection struct {
	stop chan struct{} // closed when the motion ends
	done chan struct{} // closed when the verdict is ready

	// guarded by Camera.mu
	settings models.DetectSettings
	labels   []string
	answers  int
	failed   bool
	missed   bool // motion went on after the last frame allowed
}

func (d *detection) verdict() (string, []string) {
	switch {
	case len(d.labels) > 0:
		return models.Matched, d.labels
	case !d.failed && !d.missed && d.answers >= 2:
		return models.NothingFound, nil
	}
	return models.Unchecked, nil
}

// newDetection returns nil when detection is off for this camera.
func (c *Camera) newDetection() *detection {
	if c.detector == nil || c.detectCfg == nil {
		return nil
	}
	s := c.detectCfg()
	if s.Mode == models.DetectOff {
		return nil
	}
	return &detection{settings: s, stop: make(chan struct{}), done: make(chan struct{})}
}

func (c *Camera) classify(d *detection) {
	defer close(d.done)
	ctx := c.context()
	tick := time.NewTicker(c.detectEvery)
	defer tick.Stop()
	for sent := 0; ; {
		c.mu.Lock()
		frame, age := c.jpeg, time.Since(c.jpegAt)
		c.mu.Unlock()
		if sent >= detectMaxFrames {
			// still moving an interval after the last frame
			c.mu.Lock()
			d.missed = true
			c.mu.Unlock()
			return
		}
		if frame != nil && age <= c.frameMaxAge {
			sent++
			preds, err := c.detector.Detect(ctx, frame)
			c.mu.Lock()
			if err != nil {
				if !d.failed {
					log.Printf("[%s] detecção falhou: %v", c.cfg.Name, err)
				}
				d.failed = true
			} else {
				d.answers++
				d.labels = d.settings.Matches(preds)
			}
			matched, failed := len(d.labels) > 0, d.failed
			c.mu.Unlock()
			if (matched || failed) && d.settings.AlarmOnlyOnMatch && c.hooks.Changed != nil {
				c.hooks.Changed(c) // the alarm was waiting for this
			}
			if matched {
				log.Printf("[%s] detectado: %s", c.cfg.Name, strings.Join(d.labels, ", "))
				return
			}
		}
		select {
		case <-d.stop:
			return
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
