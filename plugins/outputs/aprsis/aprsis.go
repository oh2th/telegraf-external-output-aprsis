package aprsis

import (
	"bufio"
	"errors"
	"fmt"
	"math"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/influxdata/telegraf"
	"github.com/influxdata/telegraf/plugins/outputs"
)

const (
	defaultServer         = "rotate.aprs2.net:14580"
	defaultSymbolTable    = "/"
	defaultSymbolCode     = ">"
	defaultDeviceField    = "device"
	defaultConnectTimeout = 10 * time.Second
	toCall                = "APTG01"
)

func init() {
	outputs.Add("aprsis", func() telegraf.Output {
		return &APRSIS{
			Server:       defaultServer,
			SymbolTable:  defaultSymbolTable,
			SymbolCode:   defaultSymbolCode,
			DeviceField:  defaultDeviceField,
			SmartBeacon:  DefaultSmartBeaconConfig(),
			stationState: make(map[string]*beaconState),
		}
	})
}

type APRSIS struct {
	Callsign    string            `toml:"callsign"`
	Passcode    string            `toml:"passcode"`
	Server      string            `toml:"server"`
	SymbolTable string            `toml:"symbol_table"`
	SymbolCode  string            `toml:"symbol_code"`
	Comment     string            `toml:"comment"`
	DeviceField string            `toml:"device_field"`
	SmartBeacon SmartBeaconConfig `toml:"smartbeacon"`
	Log         telegraf.Logger   `toml:"-"`

	mu           sync.Mutex
	conn         net.Conn
	writer       *bufio.Writer
	stationState map[string]*beaconState
}

type positionMetric struct {
	Timestamp time.Time
	Latitude  float64
	Longitude float64
	Course    float64
	HasCourse bool
	SpeedMPS  float64
	HasSpeed  bool
	AltitudeM float64
	HasAlt    bool
	Device    string
}

type beaconState struct {
	LastSent   time.Time
	LastCourse float64
	HasCourse  bool
}

func (*APRSIS) Description() string {
	return "Send APRS position reports to APRS-IS via Telegraf outputs.execd"
}

func (*APRSIS) SampleConfig() string {
	return `
  ## APRS-IS login callsign.
  callsign = "N0CALL-1"
  ## APRS-IS passcode for the callsign.
  passcode = "12345"
  ## APRS-IS server or region endpoint. Default port 14580 is added when omitted.
  server = "euro.aprs2.net:14580"
  ## APRS map symbol table and symbol code.
  symbol_table = "/"
  symbol_code = ">"
  ## Optional static comment appended to every APRS packet.
  comment = "telegraf"
  ## Tag or field name used for device identification in the comment.
  device_field = "device"

  [outputs.aprsis.smartbeacon]
    enabled = true
    low_speed_kmh = 5.0
    low_rate = 1800
    high_speed_kmh = 100.0
    high_rate = 180
    turn_time = 45
    turn_min = 20.0
    turn_slope = 60.0
`
}

func (a *APRSIS) Init() error {
	a.Callsign = strings.ToUpper(strings.TrimSpace(a.Callsign))
	a.Passcode = strings.TrimSpace(a.Passcode)
	a.Server = strings.TrimSpace(a.Server)
	if a.Server == "" {
		a.Server = defaultServer
	}
	if !strings.Contains(a.Server, ":") {
		a.Server = net.JoinHostPort(a.Server, "14580")
	}
	if a.Callsign == "" {
		return errors.New("callsign is required")
	}
	if strings.ContainsAny(a.Callsign, " \r\n\t") {
		return errors.New("callsign must not contain whitespace")
	}
	if a.Passcode == "" {
		return errors.New("passcode is required")
	}
	if strings.ContainsAny(a.Passcode, "\r\n") {
		return errors.New("passcode must not contain newlines")
	}
	if a.SymbolTable == "" {
		a.SymbolTable = defaultSymbolTable
	}
	if a.SymbolCode == "" {
		a.SymbolCode = defaultSymbolCode
	}
	if len(a.SymbolTable) != 1 || len(a.SymbolCode) != 1 {
		return errors.New("symbol_table and symbol_code must be single characters")
	}
	if a.DeviceField == "" {
		a.DeviceField = defaultDeviceField
	}
	if err := a.SmartBeacon.Validate(); err != nil {
		return err
	}
	if a.stationState == nil {
		a.stationState = make(map[string]*beaconState)
	}
	return nil
}

func (*APRSIS) Connect() error {
	return nil
}

func (a *APRSIS) Close() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.closeLocked()
}

func (a *APRSIS) Write(metrics []telegraf.Metric) error {
	var errs []string

	for _, metric := range metrics {
		position, ok, err := a.metricToPosition(metric)
		if err != nil {
			a.logError("failed to decode metric %q: %v", metric.Name(), err)
			continue
		}
		if !ok {
			continue
		}

		stateKey := position.Device
		if stateKey == "" {
			stateKey = a.Callsign
		}
		if !a.shouldSend(stateKey, position) {
			continue
		}

		packet, err := a.buildPacket(position)
		if err != nil {
			a.logError("failed to format APRS packet: %v", err)
			continue
		}
		if err := a.sendPacket(packet); err != nil {
			errs = append(errs, err.Error())
			a.logError("failed to send APRS packet: %v", err)
			continue
		}
		a.markSent(stateKey, position)
	}

	if len(errs) > 0 {
		return errors.New(strings.Join(errs, "; "))
	}
	return nil
}

func (a *APRSIS) metricToPosition(metric telegraf.Metric) (positionMetric, bool, error) {
	latValue, ok := metric.GetField("latitude")
	if !ok {
		return positionMetric{}, false, nil
	}
	lonValue, ok := metric.GetField("longitude")
	if !ok {
		return positionMetric{}, false, nil
	}
	if fixValue, ok := metric.GetField("fix_status"); ok && !isValidFix(fixValue) {
		return positionMetric{}, false, nil
	}

	latitude, err := toFloat64(latValue)
	if err != nil {
		return positionMetric{}, false, fmt.Errorf("latitude: %w", err)
	}
	longitude, err := toFloat64(lonValue)
	if err != nil {
		return positionMetric{}, false, fmt.Errorf("longitude: %w", err)
	}
	if math.Abs(latitude) > 90 || math.Abs(longitude) > 180 {
		return positionMetric{}, false, nil
	}

	position := positionMetric{
		Timestamp: metric.Time(),
		Latitude:  latitude,
		Longitude: longitude,
		Device:    a.metricDevice(metric),
	}

	if value, ok := metric.GetField("angle"); ok {
		if course, err := toFloat64(value); err == nil {
			position.Course = normalizeCourse(course)
			position.HasCourse = true
		}
	}
	if value, ok := metric.GetField("speed"); ok {
		if speed, err := toFloat64(value); err == nil && speed >= 0 {
			position.SpeedMPS = speed
			position.HasSpeed = true
		}
	}
	if value, ok := metric.GetField("altitude"); ok {
		if altitude, err := toFloat64(value); err == nil {
			position.AltitudeM = altitude
			position.HasAlt = true
		}
	}

	return position, true, nil
}

func (a *APRSIS) metricDevice(metric telegraf.Metric) string {
	if a.DeviceField == "" {
		return ""
	}
	if value, ok := metric.GetTag(a.DeviceField); ok {
		return sanitizeText(value)
	}
	if value, ok := metric.GetField(a.DeviceField); ok {
		return sanitizeText(fmt.Sprint(value))
	}
	return ""
}

func (a *APRSIS) buildPacket(position positionMetric) (string, error) {
	latitude, err := formatLatitude(position.Latitude)
	if err != nil {
		return "", err
	}
	longitude, err := formatLongitude(position.Longitude)
	if err != nil {
		return "", err
	}

	course := 0
	if position.HasCourse {
		course = int(math.Round(normalizeCourse(position.Course))) % 360
	}
	speed := 0
	if position.HasSpeed {
		speed = int(math.Round(position.SpeedMPS * 1.9438444924406))
		if speed < 0 {
			speed = 0
		}
		if speed > 999 {
			speed = 999
		}
	}
	altitude := 0
	if position.HasAlt {
		altitude = int(math.Round(position.AltitudeM * 3.2808398950131))
		if altitude < 0 {
			altitude = 0
		}
		if altitude > 999999 {
			altitude = 999999
		}
	}

	comment := sanitizeText(strings.TrimSpace(a.Comment))
	if position.Device != "" {
		if comment == "" {
			comment = "device=" + position.Device
		} else {
			comment = comment + " device=" + position.Device
		}
	}
	if comment != "" {
		comment = " " + comment
	}

	body := fmt.Sprintf("!%s%s%s%s%03d/%03d/A=%06d%s", latitude, a.SymbolTable, longitude, a.SymbolCode, course, speed, altitude, comment)
	return fmt.Sprintf("%s>%s,TCPIP*:%s", a.Callsign, toCall, body), nil
}

func (a *APRSIS) shouldSend(stateKey string, position positionMetric) bool {
	if !a.SmartBeacon.Enabled {
		return true
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	state := a.stateLocked(stateKey)
	return shouldBeacon(state, a.SmartBeacon, position)
}

func (a *APRSIS) markSent(stateKey string, position positionMetric) {
	a.mu.Lock()
	defer a.mu.Unlock()

	state := a.stateLocked(stateKey)
	state.LastSent = position.Timestamp
	if position.HasCourse {
		state.LastCourse = normalizeCourse(position.Course)
		state.HasCourse = true
	}
}

func (a *APRSIS) stateLocked(stateKey string) *beaconState {
	state, ok := a.stationState[stateKey]
	if !ok {
		state = &beaconState{}
		a.stationState[stateKey] = state
	}
	return state
}

func (a *APRSIS) sendPacket(packet string) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	if err := a.writePacketLocked(packet); err == nil {
		return nil
	}
	if err := a.closeLocked(); err != nil {
		a.logError("failed to close APRS-IS connection: %v", err)
	}
	return a.writePacketLocked(packet)
}

func (a *APRSIS) writePacketLocked(packet string) error {
	if err := a.ensureConnectedLocked(); err != nil {
		return err
	}
	if err := a.conn.SetDeadline(time.Now().Add(defaultConnectTimeout)); err != nil {
		return err
	}
	if _, err := a.writer.WriteString(packet + "\r\n"); err != nil {
		return err
	}
	return a.writer.Flush()
}

func (a *APRSIS) ensureConnectedLocked() error {
	if a.conn != nil && a.writer != nil {
		return nil
	}

	conn, err := net.DialTimeout("tcp", a.Server, defaultConnectTimeout)
	if err != nil {
		return err
	}
	writer := bufio.NewWriter(conn)
	if err := conn.SetDeadline(time.Now().Add(defaultConnectTimeout)); err != nil {
		_ = conn.Close()
		return err
	}
	if _, err := writer.WriteString(fmt.Sprintf("user %s pass %s vers telegraf-external-output-aprsis 0.1\r\n", a.Callsign, a.Passcode)); err != nil {
		_ = conn.Close()
		return err
	}
	if err := writer.Flush(); err != nil {
		_ = conn.Close()
		return err
	}

	a.conn = conn
	a.writer = writer
	return nil
}

func (a *APRSIS) closeLocked() error {
	var err error
	if a.conn != nil {
		err = a.conn.Close()
	}
	a.conn = nil
	a.writer = nil
	return err
}

func (a *APRSIS) logError(format string, args ...interface{}) {
	if a.Log != nil {
		a.Log.Errorf(format, args...)
	}
}

func toFloat64(value interface{}) (float64, error) {
	switch v := value.(type) {
	case float64:
		return v, nil
	case float32:
		return float64(v), nil
	case int:
		return float64(v), nil
	case int64:
		return float64(v), nil
	case int32:
		return float64(v), nil
	case int16:
		return float64(v), nil
	case int8:
		return float64(v), nil
	case uint:
		return float64(v), nil
	case uint64:
		return float64(v), nil
	case uint32:
		return float64(v), nil
	case uint16:
		return float64(v), nil
	case uint8:
		return float64(v), nil
	case string:
		return 0, fmt.Errorf("unexpected string value %q", v)
	default:
		return 0, fmt.Errorf("unsupported type %T", value)
	}
}

func isValidFix(value interface{}) bool {
	switch v := value.(type) {
	case bool:
		return v
	default:
		fix, err := toFloat64(value)
		return err == nil && fix > 0
	}
}

func sanitizeText(value string) string {
	value = strings.Map(func(r rune) rune {
		switch {
		case r == '\r' || r == '\n':
			return ' '
		case r < 32:
			return -1
		default:
			return r
		}
	}, value)
	return strings.Join(strings.Fields(value), " ")
}
