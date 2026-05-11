package aprsis

import (
	"testing"
	"time"
)

func TestBuildPacket(t *testing.T) {
	plugin := &APRSIS{
		Callsign:    "OH2TH-10",
		SymbolTable: "/",
		SymbolCode:  ">",
		Comment:     "telegraf",
	}

	packet, err := plugin.buildPacket(positionMetric{
		Latitude:  60.196879,
		Longitude: 24.590172,
		Course:    359.5,
		HasCourse: true,
		SpeedMPS:  0,
		HasSpeed:  true,
		AltitudeM: 25.5,
		HasAlt:    true,
		Device:    "goa753",
	})
	if err != nil {
		t.Fatalf("buildPacket returned error: %v", err)
	}

	want := "OH2TH-10>APTG01,TCPIP*:!6011.81N/02435.41E>000/000/A=000084 telegraf device=goa753"
	if packet != want {
		t.Fatalf("unexpected packet\nwant: %s\n got: %s", want, packet)
	}
}

func TestShouldBeaconUsesTurnLogic(t *testing.T) {
	config := SmartBeaconConfig{
		Enabled:      true,
		LowSpeedKMH:  5,
		LowRate:      1800,
		HighSpeedKMH: 100,
		HighRate:     180,
		TurnTime:     45,
		TurnMin:      20,
		TurnSlope:    60,
	}
	state := &beaconState{
		LastSent:   time.Unix(0, 0),
		LastCourse: 10,
		HasCourse:  true,
	}

	position := positionMetric{
		Timestamp: time.Unix(60, 0),
		Course:    90,
		HasCourse: true,
		SpeedMPS:  15,
		HasSpeed:  true,
	}

	if !shouldBeacon(state, config, position) {
		t.Fatal("expected SmartBeacon turn logic to force a beacon")
	}
}

func TestShouldBeaconHonorsLowRateWhenStopped(t *testing.T) {
	config := SmartBeaconConfig{
		Enabled:      true,
		LowSpeedKMH:  5,
		LowRate:      1800,
		HighSpeedKMH: 100,
		HighRate:     180,
		TurnTime:     45,
		TurnMin:      20,
		TurnSlope:    60,
	}
	state := &beaconState{LastSent: time.Unix(0, 0)}

	if shouldBeacon(state, config, positionMetric{Timestamp: time.Unix(600, 0), SpeedMPS: 0, HasSpeed: true}) {
		t.Fatal("expected stopped beacon to wait for low_rate interval")
	}
	if !shouldBeacon(state, config, positionMetric{Timestamp: time.Unix(1800, 0), SpeedMPS: 0, HasSpeed: true}) {
		t.Fatal("expected stopped beacon after low_rate interval")
	}
}
