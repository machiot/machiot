package sim

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
)

// Creds is a provisioned device identity.
type Creds struct {
	DeviceID  string            `json:"device_id"`
	Secret    string            `json:"secret"`
	Board     string            `json:"board"`
	Endpoints map[string]string `json:"endpoints"`
}

// Provision exchanges a one-time token for a device identity at
// POST {server}/v1/device/provision (protocol §8).
func Provision(ctx context.Context, server, token, board, fw string) (Creds, error) {
	body, _ := json.Marshal(map[string]string{"token": token, "board": board, "fw": fw})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(server, "/")+"/v1/device/provision", bytes.NewReader(body))
	if err != nil {
		return Creds{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return Creds{}, fmt.Errorf("provision: %w", err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return Creds{}, fmt.Errorf("provision: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return Creds{}, fmt.Errorf("provision: %s: %s", resp.Status, bytes.TrimSpace(b))
	}
	c := Creds{Board: board}
	if err := json.Unmarshal(b, &c); err != nil || c.DeviceID == "" || c.Secret == "" {
		return Creds{}, errors.New("provision: response has no device_id and secret")
	}
	return c, nil
}

// LoadCreds reads credentials saved by SaveCreds. A missing file is an error
// wrapping fs.ErrNotExist.
func LoadCreds(path string) (Creds, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return Creds{}, err
	}
	var c Creds
	if err := json.Unmarshal(b, &c); err != nil || c.DeviceID == "" || c.Secret == "" || c.Board == "" {
		return Creds{}, fmt.Errorf("%s: not an machiotsim credentials file", path)
	}
	return c, nil
}

// SaveCreds writes c to path, readable only by the owner (on Windows the mode
// is not enforced; keep the file out of shared folders).
func SaveCreds(path string, c Creds) error {
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(b, '\n'), 0o600)
}
