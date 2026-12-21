package models

import (
	"reflect"
	"testing"
)

func TestDetectDefaultsAndValidation(t *testing.T) {
	d := DefaultDetect()
	if d.Mode != DetectOff || d.MinConfidence != 50 || d.AlarmOnlyOnMatch || !reflect.DeepEqual(d.Objects, []string{"person", "animal"}) {
		t.Fatalf("defaults %+v", d)
	}
	if err := d.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []DetectSettings{
		{Mode: "on", Objects: []string{"person"}, MinConfidence: 50},
		{Mode: DetectLabel, Objects: nil, MinConfidence: 50},
		{Mode: DetectLabel, Objects: []string{"car"}, MinConfidence: 50},
		{Mode: DetectLabel, Objects: []string{"person"}, MinConfidence: 0},
		{Mode: DetectLabel, Objects: []string{"person"}, MinConfidence: 101},
	} {
		if bad.Validate() == nil {
			t.Errorf("%+v was accepted", bad)
		}
	}
}

func TestDetectMatches(t *testing.T) {
	d := DetectSettings{Mode: DetectLabel, Objects: []string{"animal"}, MinConfidence: 50}
	got := d.Matches([]Prediction{{Label: "person", Confidence: 0.9}, {Label: "dog", Confidence: 0.7},
		{Label: "cat", Confidence: 0.4}, {Label: "car", Confidence: 0.9}, {Label: "dog", Confidence: 0.8}})
	if !reflect.DeepEqual(got, []string{"dog"}) {
		t.Fatalf("got %v", got)
	}
	d.Objects = []string{"person"}
	if got := d.Matches([]Prediction{{Label: "person", Confidence: 0.5}}); !reflect.DeepEqual(got, []string{"person"}) {
		t.Fatalf("got %v", got)
	}
}

func TestSaveDetectionAndCameraRemoval(t *testing.T) {
	s := testStore(t)
	def, cams, err := s.Detection()
	if err != nil || def.Mode != DetectOff || len(cams) != 0 {
		t.Fatalf("fresh: %+v %v %v", def, cams, err)
	}
	def.Mode = DetectLabel
	door := DetectSettings{Mode: DetectFilter, Objects: []string{"person"}, MinConfidence: 70, AlarmOnlyOnMatch: true}
	if err := s.SaveDetection(def, map[string]DetectSettings{"door": door}); err != nil {
		t.Fatal(err)
	}
	s.SaveRetention(RetentionSettings{DefaultDays: 3}) // must not touch detection
	def2, cams, _ := s.Detection()
	if def2.Mode != DetectLabel || !reflect.DeepEqual(cams["door"], door) {
		t.Fatalf("got %+v %+v", def2, cams)
	}
	s.DeleteCamera("door")
	if _, cams, _ = s.Detection(); len(cams) != 0 {
		t.Fatalf("removed camera kept %+v", cams)
	}
}
