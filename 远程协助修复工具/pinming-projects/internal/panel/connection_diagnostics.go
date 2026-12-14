package panel

import (
	"encoding/json"
	"net/http"
	"time"
)

// ReportProjectConnectionDiagnostics uploads a batch using the signed-in user's website token.
func (c *Client) ReportProjectConnectionDiagnostics(token string, records []json.RawMessage) error {
	client := *c
	client.On401 = nil
	client.http = &http.Client{
		Timeout:       min(c.Timeout, 5*time.Second),
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	_, err := client.do(http.MethodPost, "/api/desktop/project-connection-diagnostics", token, struct {
		Records []json.RawMessage `json:"records"`
	}{Records: records})
	return err
}
