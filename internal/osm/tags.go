package osm

import (
	"math"
	"strconv"
	"strings"
)

// Default speeds in km/h, used when a way has no usable maxspeed tag.
// They are deliberately conservative "typical travel speed" values rather
// than legal limits. Change them here; the README documents them.
const (
	SpeedMotorway     = 80.0
	SpeedTrunk        = 70.0
	SpeedPrimary      = 60.0
	SpeedSecondary    = 50.0
	SpeedTertiary     = 40.0
	SpeedUnclassified = 40.0
	SpeedResidential  = 30.0
	SpeedLivingStreet = 15.0
	SpeedService      = 20.0
	// LinkFactor scales the parent class speed for *_link ramps.
	LinkFactor = 0.7
)

var baseSpeeds = map[string]float64{
	"motorway":      SpeedMotorway,
	"trunk":         SpeedTrunk,
	"primary":       SpeedPrimary,
	"secondary":     SpeedSecondary,
	"tertiary":      SpeedTertiary,
	"unclassified":  SpeedUnclassified,
	"residential":   SpeedResidential,
	"living_street": SpeedLivingStreet,
	"service":       SpeedService,
}

// tagMap is a small lookup helper over a way's tag list. Ways have few
// tags, so a linear scan beats building a map.
type tagMap []Tag

func (t tagMap) get(k string) string {
	for _, kv := range t {
		if kv.Key == k {
			return kv.Value
		}
	}
	return ""
}

// DefaultSpeed returns the default speed for a highway class, or 0 if the
// class is not drivable.
func DefaultSpeed(highway string) float64 {
	if s, ok := baseSpeeds[highway]; ok {
		return s
	}
	if parent, ok := strings.CutSuffix(highway, "_link"); ok {
		if s, ok := baseSpeeds[parent]; ok && parent != "living_street" && parent != "service" &&
			parent != "residential" && parent != "unclassified" {
			return s * LinkFactor
		}
	}
	return 0
}

// IsDrivable reports whether a way with these tags is part of the car
// network. Rules (see the README):
//   - highway must be one of the classes in baseSpeeds or a *_link of
//     motorway/trunk/primary/secondary/tertiary;
//   - access=no/private excludes the way unless motor_vehicle=yes;
//   - motor_vehicle=no excludes it;
//   - service=parking_aisle/driveway excludes it;
//   - area=yes excludes it (a closed highway polygon is a square, not a road).
func IsDrivable(tags []Tag) bool {
	t := tagMap(tags)
	if DefaultSpeed(t.get("highway")) == 0 {
		return false
	}
	mv := t.get("motor_vehicle")
	if mv == "no" {
		return false
	}
	switch t.get("access") {
	case "no", "private":
		if mv != "yes" {
			return false
		}
	}
	switch t.get("service") {
	case "parking_aisle", "driveway":
		return false
	}
	if t.get("area") == "yes" {
		return false
	}
	return true
}

// Direction says which way(s) traffic may use a way.
type Direction uint8

// Direction values.
const (
	Both     Direction = iota // traffic in both directions
	Forward                   // only in the order of the way's nodes
	Backward                  // only against the order of the way's nodes
)

// OnewayDirection applies the one-way rules:
// oneway=yes/true/1 -> Forward; oneway=-1 -> Backward; oneway=no/false/0 ->
// Both. If oneway is absent or has another value (for example "reversible"),
// motorways, motorway links and roundabouts (junction=roundabout or
// junction=circular) default to Forward and everything else to Both.
// Conditional tags such as oneway:conditional are ignored.
func OnewayDirection(tags []Tag) Direction {
	t := tagMap(tags)
	switch t.get("oneway") {
	case "yes", "true", "1":
		return Forward
	case "-1":
		return Backward
	case "no", "false", "0":
		return Both
	}
	switch t.get("highway") {
	case "motorway", "motorway_link":
		return Forward
	}
	switch t.get("junction") {
	case "roundabout", "circular":
		return Forward
	}
	return Both
}

// ParseMaxspeed parses a maxspeed value into km/h. Accepted forms: "50",
// "50 km/h", "50kmh", "50 kph", "30 mph". Non-numeric values ("none",
// "signals", "walk", country codes such as "DE:urban"), lists ("50;30"),
// and non-positive values return ok=false.
func ParseMaxspeed(s string) (kmh float64, ok bool) {
	s = strings.TrimSpace(s)
	if s == "" || strings.ContainsAny(s, ";|") {
		return 0, false
	}
	factor := 1.0
	lower := strings.ToLower(s)
	for _, suf := range []struct {
		text   string
		factor float64
	}{{"mph", 1.609344}, {"km/h", 1}, {"kmh", 1}, {"kph", 1}} {
		if rest, ok := strings.CutSuffix(lower, suf.text); ok {
			lower = strings.TrimSpace(rest)
			factor = suf.factor
			break
		}
	}
	v, err := strconv.ParseFloat(lower, 64)
	if err != nil || v <= 0 || math.IsInf(v, 0) || math.IsNaN(v) {
		return 0, false
	}
	return v * factor, true
}

// WaySpeed returns the speed (km/h) used for a drivable way: a parsable
// maxspeed wins; otherwise the class default.
func WaySpeed(tags []Tag) float64 {
	t := tagMap(tags)
	if v, ok := ParseMaxspeed(t.get("maxspeed")); ok {
		return v
	}
	return DefaultSpeed(t.get("highway"))
}

// WeightMillis converts a length and speed into a travel time in whole
// milliseconds, rounded to nearest and at least 1 (zero-weight edges are
// not allowed in the graph). Results are clamped to the uint32 range.
func WeightMillis(lengthMeters, speedKmh float64) uint32 {
	ms := math.Round(lengthMeters / (speedKmh / 3.6) * 1000)
	if !(ms >= 1) { // also catches NaN
		return 1
	}
	if ms > math.MaxUint32 {
		return math.MaxUint32
	}
	return uint32(ms)
}
