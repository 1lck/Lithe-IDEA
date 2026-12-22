package core

import "context"

// DebugAdapterEndpoint is a Core-validated TCP debug endpoint returned by
// debug.validateAdapterEndpoint. Remote is true whenever Core could not prove
// Host is a loopback address.
type DebugAdapterEndpoint struct {
	Host   string `json:"host"`
	Port   int    `json:"port"`
	Remote bool   `json:"remote"`
}

type debugAdapterEndpointResponse struct {
	Host   *string `json:"host"`
	Port   *int    `json:"port"`
	Remote *bool   `json:"remote"`
}

// ValidateDebugAdapterEndpoint validates a DAP host and port through Core
// (debug.validateAdapterEndpoint) and reports whether the endpoint is remote.
func (c *Client) ValidateDebugAdapterEndpoint(ctx context.Context, host string, port int) (DebugAdapterEndpoint, error) {
	var raw debugAdapterEndpointResponse
	err := c.Execute(ctx, "debug.validateAdapterEndpoint", struct {
		Host string `json:"host"`
		Port int    `json:"port"`
	}{
		Host: host,
		Port: port,
	}, &raw)
	if err != nil {
		return DebugAdapterEndpoint{}, err
	}
	return validateDebugAdapterEndpointResponse(raw)
}

func validateDebugAdapterEndpointResponse(raw debugAdapterEndpointResponse) (DebugAdapterEndpoint, error) {
	if raw.Host == nil || *raw.Host == "" || raw.Port == nil || *raw.Port <= 0 || *raw.Port > 65535 || raw.Remote == nil {
		return DebugAdapterEndpoint{}, newParseError("debug.validateAdapterEndpoint", "adapter endpoint validation returned an incomplete response", "")
	}
	return DebugAdapterEndpoint{
		Host:   *raw.Host,
		Port:   *raw.Port,
		Remote: *raw.Remote,
	}, nil
}
