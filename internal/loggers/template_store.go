package loggers

import (
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"strings"
	"sync"
	"time"

	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"

	"github.com/DIMO-Network/shared/device"

	"github.com/pkg/errors"

	"github.com/DIMO-Network/edge-network/internal/models"
)

const (
	VINLoggerFile      = "/opt/autopi/vin-settings.json"
	PIDConfigFile      = "/opt/autopi/logger-pid-settings.json"
	TemplateURLsFile   = "/opt/autopi/template-urls.json"
	DeviceSettingsFile = "/opt/autopi/device-settings.json"
	VehicleInfoFile    = "/opt/autopi/vehicle-info.json"
	DBCFile            = "/opt/autopi/dbc-settings.dbc"
	CANDumpInfoFile    = "/opt/autopi/can-dump-info.json"
)

//go:generate mockgen -source template_store.go -destination mocks/template_store_mock.go
type SettingsStore interface {
	ReadVINConfig() (*models.VINLoggerSettings, error)
	WriteVINConfig(settings models.VINLoggerSettings) error

	ReadDBCFile() (*string, error)
	WriteDBCFile(dbcFile *string) error

	ReadPIDsConfig() (*models.TemplatePIDs, error)
	WritePIDsConfig(settings models.TemplatePIDs) error

	ReadTemplateURLs() (*device.ConfigResponse, error)
	WriteTemplateURLs(settings device.ConfigResponse) error

	ReadTemplateDeviceSettings() (*models.TemplateDeviceSettings, error)
	WriteTemplateDeviceSettings(settings models.TemplateDeviceSettings) error

	ReadVehicleInfo() (*models.VehicleInfo, error)
	WriteVehicleInfo(settings models.VehicleInfo) error
	DeleteAllSettings() error

	ReadCANDumpInfo() (*models.CANDumpInfo, error)
	// WriteCANDumpInfo sets current date on disk
	WriteCANDumpInfo() error
}

// settingsStore wraps reading and writing different configurations locally
type settingsStore struct {
	mu sync.Mutex
}

func (ts *settingsStore) DeleteAllSettings() error {
	errs := make([]error, 0, 7)
	// Call each method and collect any errors
	errs = append(errs, ts.deleteConfig(VINLoggerFile))
	errs = append(errs, ts.deleteConfig(PIDConfigFile))
	errs = append(errs, ts.deleteConfig(DeviceSettingsFile))
	errs = append(errs, ts.deleteConfig(VehicleInfoFile))
	errs = append(errs, ts.deleteConfig(TemplateURLsFile))
	errs = append(errs, ts.deleteConfig(DBCFile))
	errs = append(errs, ts.deleteConfig(CANDumpInfoFile))

	// Combine errors and print the result
	if combinedErr := combineErrors(errs); combinedErr != nil {
		return combinedErr
	}
	return nil
}

func (ts *settingsStore) ReadDBCFile() (*string, error) {
	data, err := ts.readConfig(DBCFile)
	if err != nil {
		return nil, fmt.Errorf("error reading dbc file: %s", err)
	}

	dbc := string(data)

	return &dbc, nil
}

func (ts *settingsStore) WriteDBCFile(dbcFile *string) error {
	if dbcFile == nil {
		return fmt.Errorf("dbcFile is required")
	}
	err := ts.writeConfig(DBCFile, *dbcFile)
	if err != nil {
		return fmt.Errorf("error writing dbc file: %s", err)
	}

	return nil
}

// ReadTemplateURLs reads from disk, serializes json into object.
// Checks updated_at and if older than 30d errors to force getting fresh one
func (ts *settingsStore) ReadTemplateURLs() (*device.ConfigResponse, error) {
	data, err := ts.readConfig(TemplateURLsFile)
	if err != nil {
		return nil, fmt.Errorf("error reading file: %s", err)
	}
	updatedAt := gjson.GetBytes(data, "update_at").Time()
	if time.Now().After(updatedAt.Add(time.Hour * 24 * 30)) {
		return nil, fmt.Errorf("expired template urls: %s", updatedAt)
	}
	ls := &device.ConfigResponse{}

	err = json.Unmarshal(data, ls)
	if err != nil {
		return nil, fmt.Errorf("failed to unmarshall loggersettings: %s", err)
	}

	return ls, nil
}

// WriteTemplateURLs writes the settings to disk and adds a updated_at field
func (ts *settingsStore) WriteTemplateURLs(settings device.ConfigResponse) error {
	bytes, err := json.Marshal(settings)
	if err != nil {
		return fmt.Errorf("failed to marshal settings: %s", err)
	}
	bytes, err = sjson.SetBytes(bytes, "update_at", time.Now().Format(time.RFC3339)) // default used by gjson
	if err != nil {
		return fmt.Errorf("failed to set update_at: %s", err)
	}
	return ts.writeConfig(TemplateURLsFile, string(bytes))
}

func (ts *settingsStore) ReadTemplateDeviceSettings() (*models.TemplateDeviceSettings, error) {
	data, err := ts.readConfig(DeviceSettingsFile)
	if err != nil {
		return nil, fmt.Errorf("error reading file: %s", err)
	}
	ls := &models.TemplateDeviceSettings{}

	err = json.Unmarshal(data, ls)
	if err != nil {
		return nil, fmt.Errorf("failed to unmarshall loggersettings: %s", err)
	}

	// set's the default value for min voltage
	if ls.MinVoltageOBDLoggers == 0 {
		ls.MinVoltageOBDLoggers = 13.3
	}

	return ls, nil
}

func (ts *settingsStore) WriteTemplateDeviceSettings(settings models.TemplateDeviceSettings) error {
	err := ts.writeConfig(DeviceSettingsFile, settings)
	if err != nil {
		return err
	}

	return nil
}

// NewTemplateStore instantiates new instance of class used to read and write local configuration files
func NewTemplateStore() SettingsStore {
	return &settingsStore{}
}

func (ts *settingsStore) ReadVINConfig() (*models.VINLoggerSettings, error) {
	data, err := ts.readConfig(VINLoggerFile)
	if err != nil {
		return nil, fmt.Errorf("error reading file: %s", err)
	}
	ls := &models.VINLoggerSettings{}

	err = json.Unmarshal(data, ls)
	if err != nil {
		return nil, fmt.Errorf("failed to unmarshall loggersettings: %s", err)
	}

	return ls, nil
}

func (ts *settingsStore) WriteVINConfig(settings models.VINLoggerSettings) error {
	err := ts.writeConfig(VINLoggerFile, settings)
	if err != nil {
		return err
	}

	return nil
}

func (ts *settingsStore) ReadPIDsConfig() (*models.TemplatePIDs, error) {
	data, err := ts.readConfig(PIDConfigFile)
	if err != nil {
		return nil, fmt.Errorf("error reading file: %s", err)
	}
	ls := &models.TemplatePIDs{}

	err = json.Unmarshal(data, ls)
	if err != nil {
		return nil, fmt.Errorf("failed to unmarshall loggersettings: %s", err)
	}

	return ls, nil
}

func (ts *settingsStore) WritePIDsConfig(settings models.TemplatePIDs) error {
	err := ts.writeConfig(PIDConfigFile, settings)
	if err != nil {
		return err
	}

	return nil
}

func (ts *settingsStore) ReadVehicleInfo() (*models.VehicleInfo, error) {
	data, err := ts.readConfig(VehicleInfoFile)
	if err != nil {
		return nil, fmt.Errorf("error reading file: %s", err)
	}
	vi := &models.VehicleInfo{}

	err = json.Unmarshal(data, vi)
	if err != nil {
		return nil, fmt.Errorf("failed to unmarshall vehicleInfo: %s", err)
	}

	return vi, nil
}

func (ts *settingsStore) WriteVehicleInfo(settings models.VehicleInfo) error {
	err := ts.writeConfig(VehicleInfoFile, settings)
	if err != nil {
		return err
	}

	return nil
}

func (ts *settingsStore) ReadCANDumpInfo() (*models.CANDumpInfo, error) {
	data, err := ts.readConfig(CANDumpInfoFile)
	if err != nil {
		return nil, fmt.Errorf("error reading file: %s", err)
	}
	cdi := &models.CANDumpInfo{}

	err = json.Unmarshal(data, cdi)
	if err != nil {
		return nil, fmt.Errorf("failed to unmarshall vehicleInfo: %s", err)
	}

	return cdi, nil
}

// WriteCANDumpInfo just sets the date to now
func (ts *settingsStore) WriteCANDumpInfo() error {
	d := models.CANDumpInfo{DateExecuted: time.Now()}

	err := ts.writeConfig(CANDumpInfoFile, d)
	if err != nil {
		return err
	}

	return nil
}

func (ts *settingsStore) readConfig(filePath string) ([]byte, error) {
	ts.mu.Lock()
	defer ts.mu.Unlock()

	data, err := os.ReadFile(filePath)
	if err != nil {
		return nil, fmt.Errorf("error reading file: %s", err)
	}

	return data, nil
}

// WriteConfig writes the config file in json format to tmp folder, overwriting anything already existing.
// if the settings are a string, will not try to json marshal
func (ts *settingsStore) writeConfig(filePath string, settings interface{}) error {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	// Open the file for writing (create if it doesn't exist)
	file, err := os.Create(filePath)
	if err != nil {
		return fmt.Errorf("error creating file: %s", err)
	}
	defer file.Close()

	var data []byte

	if reflect.TypeOf(settings).Kind() == reflect.String {
		data = []byte(settings.(string))
	} else {
		data, err = json.Marshal(settings)
		if err != nil {
			return err
		}
	}

	_, err = file.Write(data)
	if err != nil {
		return fmt.Errorf("error writing file: %s", err)
	}
	return nil
}

func (ts *settingsStore) deleteConfig(filePath string) error {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	// Open the file for writing (create if it doesn't exist)
	err := os.Remove(filePath)
	if err != nil {
		return fmt.Errorf("error deleting file: %s", err)
	}

	return nil
}

// CombineErrors combines multiple errors into a single error
func combineErrors(errorList []error) error {
	var errorMessages []string
	for _, err := range errorList {
		if err != nil {
			errorMessages = append(errorMessages, err.Error())
		}
	}
	if len(errorMessages) == 0 {
		return nil
	}
	return errors.New(strings.Join(errorMessages, "; "))
}
