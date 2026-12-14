package meshtimezone

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

type observationTransport func(*http.Request) (*http.Response, error)

func (f observationTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func echo(body string, code int) *http.Response {
	return &http.Response{StatusCode: code, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}
}
func TestObservationUsesReturnedPublicIPAndCountry(t *testing.T) {
	client := &http.Client{Transport: observationTransport(func(r *http.Request) (*http.Response, error) {
		return echo("ip=203.0.113.11\nloc=KR\nwarp=off", 200), nil
	})}
	observation, err := Observe(context.Background(), client)
	if err != nil || observation.IP != "203.0.113.11" || observation.Country != "KR" {
		t.Fatal(observation, err)
	}
	state, iana, err := ForCountry(observation.Country)
	if err != nil || state.ID != "Korea Standard Time" || iana != "Asia/Seoul" {
		t.Fatal(state, iana, err)
	}
}
func TestObservationFallbackKeepsSuppliedConnectionAndRejectsPrivateIP(t *testing.T) {
	var hosts []string
	client := &http.Client{Transport: observationTransport(func(r *http.Request) (*http.Response, error) {
		hosts = append(hosts, r.URL.Host)
		if len(hosts) == 1 {
			return echo("ip=192.168.43.243\nloc=JP", 200), nil
		}
		return echo("ip=203.0.113.11\nloc=SG", 200), nil
	})}
	observation, err := Observe(context.Background(), client)
	if err != nil || observation.Country != "SG" || len(hosts) != 2 || hosts[1] != "www.cloudflare.com" {
		t.Fatal(observation, hosts, err)
	}
}
func TestObservationDoesNotFollowRedirectOrInventRegion(t *testing.T) {
	calls := 0
	client := &http.Client{Transport: observationTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		response := echo("challenge", 302)
		response.Header.Set("Location", "https://unexpected.example/")
		return response, nil
	})}
	if observation, err := Observe(context.Background(), client); err == nil || observation.IP != "" || calls != 2 {
		t.Fatal(observation, calls, err)
	}
}
