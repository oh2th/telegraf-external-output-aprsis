package aprsis

import (
	"fmt"
	"math"
)

type SmartBeaconConfig struct {
	Enabled      bool    `toml:"enabled"`
	LowSpeedKMH  float64 `toml:"low_speed_kmh"`
	LowRate      int     `toml:"low_rate"`
	HighSpeedKMH float64 `toml:"high_speed_kmh"`
	HighRate     int     `toml:"high_rate"`
	TurnTime     int     `toml:"turn_time"`
	TurnMin      float64 `toml:"turn_min"`
	TurnSlope    float64 `toml:"turn_slope"`
}

func DefaultSmartBeaconConfig() SmartBeaconConfig {
	return SmartBeaconConfig{
		Enabled:      false,
		LowSpeedKMH:  5,
		LowRate:      1800,
		HighSpeedKMH: 100,
		HighRate:     180,
		TurnTime:     45,
		TurnMin:      20,
		TurnSlope:    60,
	}
}

func (c SmartBeaconConfig) Validate() error {
	if !c.Enabled {
		return nil
	}
	if c.LowSpeedKMH <= 0 {
		return fmt.Errorf("smartbeacon.low_speed_kmh must be > 0")
	}
	if c.HighSpeedKMH < c.LowSpeedKMH {
		return fmt.Errorf("smartbeacon.high_speed_kmh must be >= low_speed_kmh")
	}
	if c.LowRate <= 0 || c.HighRate <= 0 {
		return fmt.Errorf("smartbeacon rates must be > 0")
	}
	if c.LowRate < c.HighRate {
		return fmt.Errorf("smartbeacon.low_rate must be >= high_rate")
	}
	if c.TurnTime < 0 || c.TurnMin < 0 || c.TurnSlope < 0 {
		return fmt.Errorf("smartbeacon turn settings must be >= 0")
	}
	return nil
}

func shouldBeacon(state *beaconState, config SmartBeaconConfig, position positionMetric) bool {
	if state == nil || state.LastSent.IsZero() {
		return true
	}

	elapsed := int(position.Timestamp.Sub(state.LastSent).Seconds())
	if elapsed < 0 {
		elapsed = 0
	}

	speedKMH := 0.0
	if position.HasSpeed {
		speedKMH = position.SpeedMPS * 3.6
	}
	beaconRate := config.LowRate
	if speedKMH >= config.LowSpeedKMH {
		if speedKMH >= config.HighSpeedKMH {
			beaconRate = config.HighRate
		} else if speedKMH > 0 {
			beaconRate = int(math.Round(float64(config.HighRate) * config.HighSpeedKMH / speedKMH))
			if beaconRate > config.LowRate {
				beaconRate = config.LowRate
			}
			if beaconRate < config.HighRate {
				beaconRate = config.HighRate
			}
		}

		if config.TurnTime > 0 && position.HasCourse && state.HasCourse && elapsed >= config.TurnTime {
			turnThreshold := config.TurnMin
			if speedKMH > 0 {
				turnThreshold += config.TurnSlope / speedKMH
			}
			if angularDifference(state.LastCourse, position.Course) > turnThreshold {
				return true
			}
		}
	}

	return elapsed >= beaconRate
}

func formatLatitude(latitude float64) (string, error) {
	if math.Abs(latitude) > 90 {
		return "", fmt.Errorf("latitude %.6f out of range", latitude)
	}
	cardinal := 'N'
	if latitude < 0 {
		cardinal = 'S'
	}
	abs := math.Abs(latitude)
	degrees := int(abs)
	minutes := (abs - float64(degrees)) * 60
	return fmt.Sprintf("%02d%05.2f%c", degrees, minutes, cardinal), nil
}

func formatLongitude(longitude float64) (string, error) {
	if math.Abs(longitude) > 180 {
		return "", fmt.Errorf("longitude %.6f out of range", longitude)
	}
	cardinal := 'E'
	if longitude < 0 {
		cardinal = 'W'
	}
	abs := math.Abs(longitude)
	degrees := int(abs)
	minutes := (abs - float64(degrees)) * 60
	return fmt.Sprintf("%03d%05.2f%c", degrees, minutes, cardinal), nil
}

func normalizeCourse(course float64) float64 {
	course = math.Mod(course, 360)
	if course < 0 {
		course += 360
	}
	return course
}

func angularDifference(a, b float64) float64 {
	diff := math.Abs(normalizeCourse(a) - normalizeCourse(b))
	if diff > 180 {
		return 360 - diff
	}
	return diff
}
