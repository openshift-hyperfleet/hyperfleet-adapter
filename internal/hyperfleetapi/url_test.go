package hyperfleetapi

import (
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGetOrigin(t *testing.T) {
	for _, tc := range []struct {
		name string
		raw  string
		want apiOrigin
	}{
		{"HTTP omitted port", "http://API.Example.com/fleet", apiOrigin{scheme: "http", host: "api.example.com"}},
		{"HTTPS omitted port", "https://API.Example.com/fleet", apiOrigin{scheme: "https", host: "api.example.com"}},
		{
			"explicit default port", "https://api.EXAMPLE.com:443",
			apiOrigin{scheme: "https", host: "api.example.com:443"},
		},
		{
			"port with leading zero", "https://api.example.com:08443",
			apiOrigin{scheme: "https", host: "api.example.com:08443"},
		},
		{
			"uncompressed IPv6 spelling", "https://[2001:0DB8:0:0:0:0:0:1]:443",
			apiOrigin{scheme: "https", host: "[2001:0db8:0:0:0:0:0:1]:443"},
		},
		{
			"ASCII punycode hostname", "https://XN--BCHER-KVA.example",
			apiOrigin{scheme: "https", host: "xn--bcher-kva.example"},
		},
		{
			"non-ASCII hostname", "https://bücher.example",
			apiOrigin{scheme: "https", host: "bücher.example"},
		},
		{
			"userinfo is not part of the host", "https://user@API.example.com",
			apiOrigin{scheme: "https", host: "api.example.com"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			u, err := url.Parse(tc.raw)
			require.NoError(t, err)
			got, err := getOrigin(u)
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestGetOriginRejectsInvalidURL(t *testing.T) {
	for _, tc := range []struct {
		name      string
		u         *url.URL
		wantError string
	}{
		{"unsupported scheme", &url.URL{Scheme: "ftp", Host: "api.example.com"}, "absolute HTTP or HTTPS URL"},
		{"missing hostname", &url.URL{Scheme: "https", Host: ":443"}, "with a host"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := getOrigin(tc.u)
			require.ErrorContains(t, err, tc.wantError)
		})
	}
}

func TestParseBaseURL(t *testing.T) {
	const raw = "https://API.example.com:8443/fleet/v1/"
	u, origin, err := parseBaseURL(raw)
	require.NoError(t, err)
	require.NotNil(t, u)
	assert.Equal(t, raw, u.String())
	assert.Equal(t, apiOrigin{scheme: "https", host: "api.example.com:8443"}, origin)

	for _, tc := range []struct {
		name, suffix, wantError string
	}{
		{"query", "?region=west", "query or fragment"},
		{"empty query", "?", "query or fragment"},
		{"fragment", "#section", "query or fragment"},
		{"empty fragment", "#", "query or fragment"},
		{"ambiguous path", "/clusters", "ambiguous path"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := parseBaseURL(raw + tc.suffix)
			require.ErrorContains(t, err, tc.wantError)
		})
	}
}

func TestValidatePath(t *testing.T) {
	for _, tc := range []struct {
		name, path string
		wantError  bool
	}{
		{"normal path", "/fleet/clusters", false},
		{"trailing slash", "/fleet/clusters/", false},
		{"escaped segment content", "/fleet/us%20west", false},
		{"traversal", "/fleet/../clusters", true},
		{"encoded slash", "/fleet%2Fclusters", true},
		{"encoded backslash", "/fleet%5Cclusters", true},
		{"double-encoded escape", "/fleet/%2561", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			u, err := url.Parse(tc.path)
			require.NoError(t, err)
			err = validatePath(u)
			if tc.wantError {
				require.ErrorContains(t, err, "ambiguous path")
				return
			}
			require.NoError(t, err)
		})
	}
}
