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

func TestUSLocationMustMatchTheObservedExit(t *testing.T) {
	observed := Observation{IP: "203.0.113.13", Country: "US"}
	for _, tc := range []struct {
		ip, country, zone, want string
	}{
		{observed.IP, "US", "America/Los_Angeles", "Pacific Standard Time"},
		{observed.IP, "US", "America/New_York", "Eastern Standard Time"},
		{observed.IP, "US", "America/Phoenix", "US Mountain Standard Time"},
		{observed.IP, "US", "", ""},
		{"203.0.113.12", "US", "America/Los_Angeles", ""},
		{observed.IP, "CA", "America/Los_Angeles", ""},
	} {
		client := &http.Client{Transport: observationTransport(func(r *http.Request) (*http.Response, error) {
			if r.URL.String() != geoURL {
				t.Fatalf("unexpected geolocation URL: %s", r.URL)
			}
			return echo(`{"ip":"`+tc.ip+`","country_code":"`+tc.country+`","timezone":"`+tc.zone+`"}`, 200), nil
		})}
		located, err := Locate(context.Background(), client, observed)
		if err == nil {
			var target State
			target, _, err = located.Target()
			if target.ID != tc.want || (tc.want != "" && !allowedTarget(target)) {
				t.Fatalf("target for %+v: %+v", tc, target)
			}
		}
		if (err != nil) != (tc.want == "") {
			t.Fatalf("unexpected location outcome for %+v: %v", tc, err)
		}
	}
}
