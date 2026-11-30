package hyperfleetapi

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strings"
)

const maxRedirects = 10

var (
	errRedirectOrigin = errors.New("HyperFleet API redirect must remain on the configured origin")
	errRedirectLimit  = fmt.Errorf("stopped after %d redirects", maxRedirects)
	percentEscape     = regexp.MustCompile(`%[0-9a-fA-F]{2}`)
)

type apiOrigin struct {
	scheme string
	host   string
}

func getOrigin(u *url.URL) (apiOrigin, error) {
	if u == nil || u.Opaque != "" || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return apiOrigin{}, errors.New("URL must be an absolute HTTP or HTTPS URL with a host")
	}

	// Ignore host case but preserve IPv6 notation and any explicit port.
	return apiOrigin{scheme: u.Scheme, host: strings.ToLower(u.Host)}, nil
}

func validatePath(u *url.URL) error {
	if u.Path == "" || u.Path == "/" {
		return nil
	}
	// Compare paths only when decoding and path normalization cannot change
	// segment boundaries. Also reject escapes that survive the first decode.
	escaped := strings.ToLower(u.EscapedPath())
	trimmed := strings.TrimSuffix(u.Path, "/")
	if path.Clean(trimmed) != trimmed || strings.Contains(escaped, "%2f") ||
		percentEscape.MatchString(u.Path) || strings.ContainsFunc(u.Path, func(r rune) bool {
		return r == '\\' || r < 32 || r == 127
	}) {
		return errors.New("URL contains an ambiguous path")
	}
	return nil
}

// ValidateBaseURL checks whether raw is a valid base URL for NewClient.
func ValidateBaseURL(raw string) error {
	_, _, err := parseBaseURL(raw)
	return err
}

func parseBaseURL(raw string) (*url.URL, apiOrigin, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, apiOrigin{}, errors.New("malformed URL")
	}
	origin, err := getOrigin(u)
	if err != nil {
		return nil, apiOrigin{}, err
	}
	if u.ForceQuery || u.RawQuery != "" || strings.Contains(raw, "#") {
		return nil, apiOrigin{}, errors.New("URL must not contain a query or fragment")
	}
	if err := validatePath(u); err != nil {
		return nil, apiOrigin{}, err
	}
	return u, origin, nil
}

// resolveURL validates every initial request after resolving it. Relative paths
// are appended to the base path, even when they start with a slash.
func (c *httpClient) resolveURL(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", errors.New("malformed HyperFleet API request URL")
	}
	if _, queryErr := url.QueryUnescape(u.RawQuery); queryErr != nil {
		return "", errors.New("malformed query in HyperFleet API request URL")
	}
	if !u.IsAbs() {
		if strings.HasPrefix(raw, "//") {
			return "", errors.New("HyperFleet API request URL must not contain a host without a scheme")
		}
		raw = strings.TrimSuffix(c.baseURL.String(), "/") + "/" + strings.TrimPrefix(raw, "/")
		u, err = url.Parse(raw)
		if err != nil {
			return "", errors.New("malformed HyperFleet API request URL")
		}
	}

	origin, err := getOrigin(u)
	if err != nil {
		return "", err
	}
	if origin != c.origin {
		return "", errors.New("request URL is outside the configured HyperFleet API origin")
	}
	if err := validatePath(u); err != nil {
		return "", err
	}
	basePath := strings.TrimSuffix(c.baseURL.Path, "/")
	if basePath != "" && u.Path != basePath && !strings.HasPrefix(u.Path, basePath+"/") {
		return "", errors.New("request URL is outside the configured HyperFleet API base path")
	}
	return raw, nil
}

func (c *httpClient) installRedirectPolicy() {
	// Don't modify an http.Client the caller may also use elsewhere.
	client := *c.client
	checkRedirect := client.CheckRedirect
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		// Redirects must stay on the configured origin but may leave the base path.
		origin, err := getOrigin(req.URL)
		if err != nil || origin != c.origin {
			return errRedirectOrigin
		}
		if checkRedirect != nil {
			if err := checkRedirect(req, via); err != nil {
				return err
			}
			// A custom callback can change the destination.
			origin, err := getOrigin(req.URL)
			if err != nil || origin != c.origin {
				return errRedirectOrigin
			}
		} else if len(via) >= maxRedirects { // net/http's default when CheckRedirect is nil
			return errRedirectLimit
		}
		return nil
	}
	c.client = &client
}
