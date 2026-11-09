// Package mq135 converts raw MQ-135 ADC readings into a CO2-equivalent ppm
// estimate, following the phoenix1747/MQ135 Arduino library (v1.1.1).
package mq135

import (
	"errors"
	"math"
	"slices"
)

const (
	paraA   = 116.6020682
	paraB   = 2.769034857
	corA    = .00035
	corB    = .02718
	corC    = 1.39538
	corD    = .0018
	corE    = -.003333333
	corF    = -.001923077
	corG    = 1.130128205
	atmoCO2 = 397.13

	// RLoad is the load resistance in kΩ. Its value cancels out in Rs/R0,
	// it only fixes the scale of R0 (10 matches the library default).
	RLoad = 10.0
	// ADCMax is the ADC full scale.
	ADCMax = 1023.0
)

func correctionFactor(t, h float64) float64 {
	if t < 20 {
		return corA*t*t - corB*t + corC - (h-33.)*corD
	}
	return corE*t + corF*h + corG
}

func resistance(raw float64) float64 {
	return ((ADCMax / raw) - 1.) * RLoad
}

func correctedResistance(raw int, t, h float64) (float64, bool) {
	if raw <= 0 || raw >= ADCMax {
		return 0, false
	}
	rs := resistance(float64(raw)) / correctionFactor(t, h)
	return rs, rs > 0 && !math.IsInf(rs, 0) && !math.IsNaN(rs)
}

// PPM returns the temperature/humidity corrected CO2-equivalent estimate.
func PPM(raw int, t, h, r0 float64) (float64, bool) {
	rs, ok := correctedResistance(raw, t, h)
	if !ok || r0 <= 0 {
		return 0, false
	}
	v := paraA * math.Pow(rs/r0, -paraB)
	return v, !math.IsInf(v, 0) && !math.IsNaN(v)
}

// R0 returns the corrected sensor resistance in fresh air (~400 ppm).
func R0(raw int, t, h float64) (float64, bool) {
	rs, ok := correctedResistance(raw, t, h)
	if !ok {
		return 0, false
	}
	return rs * math.Pow(atmoCO2/paraA, 1./paraB), true
}

// RawForPPM is the inverse of PPM, used to generate plausible test data.
func RawForPPM(ppm, t, h, r0 float64) int {
	rs := correctionFactor(t, h) * r0 * math.Pow(ppm/paraA, -1./paraB)
	return int(math.Round(ADCMax / (rs/RLoad + 1)))
}

// Reading is one calibration input.
type Reading struct {
	Raw         int
	Temperature float64
	Humidity    float64
}

var ErrNoData = errors.New("no usable readings")

// Calibrate returns the median R0 over the readings.
func Calibrate(readings []Reading) (float64, error) {
	var vals []float64
	for _, r := range readings {
		if v, ok := R0(r.Raw, r.Temperature, r.Humidity); ok {
			vals = append(vals, v)
		}
	}
	if len(vals) == 0 {
		return 0, ErrNoData
	}
	slices.Sort(vals)
	n := len(vals)
	if n%2 == 1 {
		return vals[n/2], nil
	}
	return (vals[n/2-1] + vals[n/2]) / 2, nil
}
