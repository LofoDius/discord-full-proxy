package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type settings struct {
	Address  string `json:"address"`
	Username string `json:"username,omitempty"`
	Password string `json:"password,omitempty"`
}

func (s settings) validate() (string, uint16, error) {
	host, portText, err := net.SplitHostPort(s.Address)
	port, portErr := strconv.ParseUint(portText, 10, 16)
	if err != nil || portErr != nil || port == 0 || host == "" || len(host) > 253 ||
		strings.ContainsAny(host, ":/@\\?# \t\r\n\x00") {
		return "", 0, errors.New("use a SOCKS5 address in the form hostname:port or IPv4:port")
	}
	if (s.Username == "") != (s.Password == "") ||
		len(s.Username) > 255 || len(s.Password) > 255 ||
		strings.IndexByte(s.Username, 0) >= 0 || strings.IndexByte(s.Password, 0) >= 0 {
		return "", 0, errors.New("provide both username and password, each between 1 and 255 bytes, or leave both empty")
	}
	return host, uint16(port), nil
}

func readSettings(path string) (settings, error) {
	f, err := os.Open(path)
	if err != nil {
		return settings{}, err
	}
	defer f.Close()
	return decodeSettings(f)
}

func decodeSettings(reader io.Reader) (settings, error) {
	var s settings
	d := json.NewDecoder(io.LimitReader(reader, 16*1024))
	d.DisallowUnknownFields()
	if err := d.Decode(&s); err != nil {
		return s, err
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return s, errors.New("expected a single JSON object in settings")
	}
	_, _, err := s.validate()
	return s, err
}

func saveSettings(path string, s settings) error {
	f, err := os.CreateTemp(filepath.Dir(path), "settings-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	enc := json.NewEncoder(f)
	enc.SetIndent("", "  ")
	writeErr := enc.Encode(s)
	closeErr := f.Close()
	if err := errors.Join(writeErr, closeErr); err != nil {
		return fmt.Errorf("save settings: %w", err)
	}
	return os.Rename(f.Name(), path)
}
