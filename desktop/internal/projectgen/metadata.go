package projectgen

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

// ReadOptions retrieves public JSON from the service the user selected in
// the wizard. Neither project values nor credentials belong on this request.
// Keep the metadata small enough for the plugin transport and do not send
// the service-specific Accept header on to another location.
func ReadOptions(ctx context.Context, address, accept string) (json.RawMessage, error) {
	const maxBytes = 512 << 10
	parsed, err := url.Parse(address)
	if err != nil || !allowedURL(parsed) || parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "" {
		return nil, errInsecureURL
	}
	client := http.Client{
		Timeout:       6 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Lithe-IDE project generator")
	req.Header.Set("Accept", accept)
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("projectgen: option service returned HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, err
	}
	object := bytes.TrimSpace(data)
	if len(data) > maxBytes || len(object) == 0 || object[0] != '{' || !json.Valid(object) {
		return nil, errors.New("projectgen: expected a JSON object of at most 512 KiB")
	}
	return object, nil
}
