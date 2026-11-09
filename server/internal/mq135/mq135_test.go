package mq135

import (
	"math"
	"testing"
)

// Reference values computed with the formulas of phoenix1747/MQ135 v1.1.1
// (getCorrectedRZero / getCorrectedPPM) with RLOAD = 10.
func TestReferenceValues(t *testing.T) {
	cases := []struct {
		raw     int
		t, h    float64
		r0      float64
		wantR0  float64
		wantPPM float64
	}{
		{312, 22.41, 47.2, 76.63, 36.77457614096754, 3032.7921243957785},
		{500, 18.0, 60.0, 76.63, 16.77049073699338, 26674.040368826845},
		{150, 25, 30, 76.63, 91.59845197021905, 242.3048457230317},
	}
	for _, c := range cases {
		r0, ok := R0(c.raw, c.t, c.h)
		if !ok || !approx(r0, c.wantR0) {
			t.Errorf("R0(%d,%v,%v) = %v, want %v", c.raw, c.t, c.h, r0, c.wantR0)
		}
		ppm, ok := PPM(c.raw, c.t, c.h, c.r0)
		if !ok || !approx(ppm, c.wantPPM) {
			t.Errorf("PPM(%d,%v,%v,%v) = %v, want %v", c.raw, c.t, c.h, c.r0, ppm, c.wantPPM)
		}
	}
}

func TestCalibratedR0YieldsAtmosphericPPM(t *testing.T) {
	r0, _ := R0(312, 22.41, 47.2)
	ppm, _ := PPM(312, 22.41, 47.2, r0)
	if !approx(ppm, atmoCO2) {
		t.Fatalf("ppm = %v, want %v", ppm, atmoCO2)
	}
}

func TestInvalid(t *testing.T) {
	for _, raw := range []int{0, -1, 1023, 2000} {
		if _, ok := PPM(raw, 20, 50, 76); ok {
			t.Errorf("PPM(%d) should be invalid", raw)
		}
	}
	if _, ok := PPM(300, 20, 50, 0); ok {
		t.Error("PPM with r0=0 should be invalid")
	}
}

func TestRawForPPM(t *testing.T) {
	raw := RawForPPM(800, 21, 45, 76.63)
	ppm, _ := PPM(raw, 21, 45, 76.63)
	if math.Abs(ppm-800)/800 > 0.02 {
		t.Fatalf("roundtrip ppm = %v", ppm)
	}
}

func TestCalibrateMedian(t *testing.T) {
	rs := []Reading{{312, 22.41, 47.2}, {500, 18, 60}, {150, 25, 30}, {0, 20, 50}}
	got, err := Calibrate(rs)
	if err != nil || !approx(got, 36.77457614096754) {
		t.Fatalf("Calibrate = %v, %v", got, err)
	}
	rs = rs[:2]
	got, _ = Calibrate(rs)
	if !approx(got, (36.77457614096754+16.77049073699338)/2) {
		t.Fatalf("even median = %v", got)
	}
	if _, err := Calibrate(nil); err != ErrNoData {
		t.Fatalf("err = %v", err)
	}
}

func approx(a, b float64) bool {
	return math.Abs(a-b) <= 1e-9*math.Max(1, math.Abs(b))
}
