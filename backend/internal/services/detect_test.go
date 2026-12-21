package services

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"litenvr/internal/config"
	"litenvr/internal/models"
)

type fakeDetector struct {
	mu    sync.Mutex
	calls int
	fn    func(call int) ([]models.Prediction, error)
}

func (f *fakeDetector) Detect(_ context.Context, _ []byte) ([]models.Prediction, error) {
	f.mu.Lock()
	f.calls++
	n := f.calls
	f.mu.Unlock()
	return f.fn(n)
}

func (f *fakeDetector) count() int { f.mu.Lock(); defer f.mu.Unlock(); return f.calls }

func nothing(int) ([]models.Prediction, error)  { return nil, nil }
func aPerson(int) ([]models.Prediction, error)  { return []models.Prediction{{Label: "person", Confidence: 0.9}}, nil }
func broken(int) ([]models.Prediction, error)   { return nil, errors.New("down") }

// detectCamera is a camera with detection on, a fresh live frame and a fast sampling interval.
func detectCamera(t *testing.T, mode string, alarmOnly bool, fn func(int) ([]models.Prediction, error)) (*Camera, *fakeDetector) {
	t.Helper()
	c := testCamera(t, "motion", 5, 10)
	f := &fakeDetector{fn: fn}
	c.detector, c.detectEvery, c.frameMaxAge = f, 2*time.Millisecond, time.Hour
	c.detectCfg = func() models.DetectSettings {
		d := models.DefaultDetect()
		d.Mode, d.AlarmOnlyOnMatch = mode, alarmOnly
		return d
	}
	c.cfg.Motion.ThresholdPct, c.cfg.Motion.HoldSeconds = 1, 15
	c.enabled, c.alertsOn = true, true
	c.jpeg, c.jpegAt = []byte("jpg"), time.Now()
	return c, f
}

// motion starts an event, waits for the condition, ends it and returns what was stored.
func motion(t *testing.T, c *Camera, until func() bool) models.Event {
	t.Helper()
	c.onRatio(5, false)
	c.onRatio(5, false)
	for i := 0; i < 500 && !until(); i++ {
		time.Sleep(2 * time.Millisecond)
	}
	time.Sleep(10 * time.Millisecond)
	c.forceEndMotion()
	c.wg.Wait()
	evs := c.Events(time.Now().Add(-time.Hour), time.Now().Add(time.Hour))
	var out []models.Event
	for _, e := range evs {
		if e.Kind == models.EventMotion {
			out = append(out, e)
		}
	}
	if len(out) != 1 {
		t.Fatalf("events %+v", evs)
	}
	return out[0]
}

func TestDetectionVerdicts(t *testing.T) {
	c, f := detectCamera(t, models.DetectLabel, false, aPerson)
	if e := motion(t, c, func() bool { return f.count() >= 1 }); e.Detection != models.Matched || len(e.Labels) != 1 || f.count() != 1 {
		t.Errorf("match: %+v after %d calls", e, f.count())
	}
	c, f = detectCamera(t, models.DetectLabel, false, nothing)
	if e := motion(t, c, func() bool { return f.count() >= 3 }); e.Detection != models.NothingFound {
		t.Errorf("nothing: %+v", e)
	}
	c, f = detectCamera(t, models.DetectLabel, false, broken)
	if e := motion(t, c, func() bool { return f.count() >= 3 }); e.Detection != models.Unchecked {
		t.Errorf("error: %+v", e)
	}
	// motion goes on long after the last frame allowed: what happened then was not looked at
	c, f = detectCamera(t, models.DetectLabel, false, nothing)
	if e := motion(t, c, func() bool { time.Sleep(60 * time.Millisecond); return f.count() >= 10 }); e.Detection != models.Unchecked || f.count() != 10 {
		t.Errorf("cap: %+v after %d calls", e, f.count())
	}
	// a stalled stream: nothing to send
	c, f = detectCamera(t, models.DetectLabel, false, nothing)
	c.frameMaxAge, c.jpegAt = time.Second, time.Now().Add(-time.Minute)
	if e := motion(t, c, func() bool { return true }); e.Detection != models.Unchecked || f.count() != 0 {
		t.Errorf("stale: %+v after %d calls", e, f.count())
	}
	c, f = detectCamera(t, models.DetectOff, false, aPerson)
	if e := motion(t, c, func() bool { return true }); e.Detection != "" || f.count() != 0 {
		t.Errorf("off: %+v", e)
	}
}

func TestEventIsVisibleWhileItsAnswerIsInFlight(t *testing.T) {
	release := make(chan struct{})
	c, f := detectCamera(t, models.DetectFilter, false, func(int) ([]models.Prediction, error) { <-release; return nil, nil })
	c.onRatio(5, false)
	c.onRatio(5, false)
	for f.count() == 0 {
		time.Sleep(time.Millisecond)
	}
	c.forceEndMotion()
	var pending bool
	for _, e := range c.Events(time.Now().Add(-time.Hour), time.Now().Add(time.Hour)) {
		pending = pending || e.Detection == models.Pending
	}
	close(release)
	c.wg.Wait()
	if !pending {
		t.Error("an event waiting for its answer disappeared")
	}
}

func TestAlarmOnlyOnMatch(t *testing.T) {
	alerting := func(fn func(int) ([]models.Prediction, error)) bool {
		c, f := detectCamera(t, models.DetectLabel, true, fn)
		c.onRatio(5, false)
		c.onRatio(5, false)
		for i := 0; i < 500 && f.count() < 2 && !c.Alerting(); i++ {
			time.Sleep(time.Millisecond)
		}
		time.Sleep(10 * time.Millisecond)
		on := c.Alerting()
		c.forceEndMotion()
		c.wg.Wait()
		return on
	}
	if alerting(nothing) {
		t.Error("alarm without a match")
	}
	if !alerting(aPerson) {
		t.Error("no alarm for a person")
	}
	if !alerting(broken) {
		t.Error("detector down must not silence the alarm")
	}
}

func TestCleanerKeepRule(t *testing.T) {
	for _, tc := range []struct {
		mode, verdict string
		keep          bool
	}{
		{models.DetectFilter, models.NothingFound, false},
		{models.DetectFilter, models.Matched, true},
		{models.DetectFilter, models.Unchecked, true},
		{models.DetectFilter, "", true},
		{models.DetectLabel, models.NothingFound, true},
	} {
		c, _ := detectCamera(t, tc.mode, false, nothing)
		at := time.Now().Add(-2 * time.Hour)
		p := putSegment(t, c, at, at.Add(5*time.Minute), 10)
		c.appendEvent(models.Event{Start: at.Add(time.Minute), End: at.Add(2 * time.Minute), Kind: models.EventMotion, Detection: tc.verdict})
		cleanOnce(&config.Config{RetentionDays: 7}, models.RetentionSettings{}, []*Camera{c})
		if exists(p) != tc.keep {
			t.Errorf("mode %s verdict %q: kept=%v", tc.mode, tc.verdict, exists(p))
		}
	}
}

func TestHTTPDetector(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f, _, err := r.FormFile("image")
		if r.URL.Path != "/v1/vision/detection" || err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		f.Close()
		w.Write([]byte(`{"success":true,"predictions":[{"label":"dog","confidence":0.8}]}`))
	}))
	defer srv.Close()
	got, err := NewHTTPDetector(srv.URL, time.Second).Detect(context.Background(), []byte("jpg"))
	if err != nil || len(got) != 1 || got[0].Label != "dog" {
		t.Fatalf("got %v %v", got, err)
	}
	if _, err := NewHTTPDetector(srv.URL+"/nope", time.Second).Detect(context.Background(), []byte("jpg")); err == nil {
		t.Fatal("an error status must be an error")
	}
}
