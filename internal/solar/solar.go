// Package solar computes sunrise and sunset with the formulas of NOAA's
// solar calculator. Plain spherical astronomy, within about a minute of the
// US Naval Observatory's tables, and no dependencies.
package solar

import (
	"math"
	"time"
)

// Kind classifies the day at a given latitude.
type Kind int

const (
	Normal      Kind = iota
	MidnightSun      // the sun never sets
	PolarNight       // the sun never rises
)

// Day holds the sun times for one calendar day at one spot. Rise and Set
// are only meaningful when K is Normal.
type Day struct {
	Rise, Set time.Time
	K         Kind
}

// Daylight is the time the sun spends above the horizon.
func (d Day) Daylight() time.Duration {
	switch d.K {
	case MidnightSun:
		return 24 * time.Hour
	case PolarNight:
		return 0
	}
	return d.Set.Sub(d.Rise)
}

const (
	j2000         = 2451545.0 // Julian date of 2000-01-01 12:00 UTC
	unixEpochJD   = 2440587.5 // Julian date of 1970-01-01 00:00 UTC
	sunAltitude   = -0.833    // horizon altitude for rise/set: refraction + solar radius
	degToRad      = math.Pi / 180
	radToDeg      = 180 / math.Pi
	secondsPerDay = 86400.0
)

// Compute returns sunrise and sunset for the calendar day of t (in t's
// location) at latitude/longitude in degrees, east and north positive.
//
// The sun's height is worked out again at each event rather than once at
// noon. Far north and south it moves enough within a day to shift sunrise
// by half an hour.
func Compute(t time.Time, lat, lon float64) Day {
	// Anchor on local solar noon so "the day of t" means the day the
	// observer's calendar shows, whatever their UTC offset is.
	y, m, d := t.Date()
	noon := float64(time.Date(y, m, d, 12, 0, 0, 0, t.Location()).Unix())
	for range 3 {
		noon -= sinceSolarNoon(noon, lon)
	}

	rise, kind := crossing(noon, lat, lon, -1)
	if kind != Normal {
		return Day{K: kind}
	}
	set, kind := crossing(noon, lat, lon, 1)
	if kind != Normal {
		return Day{K: kind}
	}
	return Day{Rise: unixToTime(rise, t.Location()), Set: unixToTime(set, t.Location()), K: Normal}
}

// crossing finds when the sun passes the horizon before (side -1) or after
// (side +1) the given solar noon, in unix seconds.
func crossing(noon, lat, lon, side float64) (float64, Kind) {
	latRad := lat * degToRad
	at := noon
	for range 12 {
		_, declination := sun(at)
		cosHA := (math.Sin(sunAltitude*degToRad) - math.Sin(latRad)*math.Sin(declination)) /
			(math.Cos(latRad) * math.Cos(declination))
		switch {
		case cosHA > 1:
			return 0, PolarNight
		case cosHA < -1:
			return 0, MidnightSun
		}
		// One degree of hour angle is four minutes.
		at += side*math.Acos(cosHA)*radToDeg*240 - sinceSolarNoon(at, lon)
	}
	return at, Normal
}

// sinceSolarNoon is the seconds from the nearest solar noon at lon to unix,
// negative before noon.
func sinceSolarNoon(unix, lon float64) float64 {
	equationOfTime, _ := sun(unix)
	minutes := math.Mod(unix/60+4*lon+equationOfTime-720, 1440)
	if minutes > 720 {
		minutes -= 1440
	} else if minutes < -720 {
		minutes += 1440
	}
	return minutes * 60
}

// sun returns the equation of time in minutes and the sun's declination in
// radians, from the low-precision series in Meeus, Astronomical Algorithms,
// that NOAA's solar calculator uses.
func sun(unix float64) (equationOfTime, declination float64) {
	c := (unix/secondsPerDay + unixEpochJD - j2000) / 36525 // Julian centuries

	meanLon := math.Mod(280.46646+c*(36000.76983+0.0003032*c), 360)
	anomaly := (357.52911 + c*(35999.05029-0.0001537*c)) * degToRad
	eccentricity := 0.016708634 - c*(0.000042037+0.0000001267*c)
	center := math.Sin(anomaly)*(1.914602-c*(0.004817+0.000014*c)) +
		math.Sin(2*anomaly)*(0.019993-0.000101*c) + math.Sin(3*anomaly)*0.000289

	node := (125.04 - 1934.136*c) * degToRad
	apparentLon := (meanLon + center - 0.00569 - 0.00478*math.Sin(node)) * degToRad
	obliquity := (23 + (26+(21.448-c*(46.815+c*(0.00059-0.001813*c)))/60)/60 +
		0.00256*math.Cos(node)) * degToRad
	declination = math.Asin(math.Sin(obliquity) * math.Sin(apparentLon))

	v := math.Tan(obliquity/2) * math.Tan(obliquity/2)
	l := meanLon * degToRad
	equationOfTime = 4 * radToDeg * (v*math.Sin(2*l) -
		2*eccentricity*math.Sin(anomaly) +
		4*eccentricity*v*math.Sin(anomaly)*math.Cos(2*l) -
		0.5*v*v*math.Sin(4*l) -
		1.25*eccentricity*eccentricity*math.Sin(2*anomaly))
	return equationOfTime, declination
}

func unixToTime(unix float64, loc *time.Location) time.Time {
	return time.Unix(int64(math.Round(unix)), 0).In(loc)
}
