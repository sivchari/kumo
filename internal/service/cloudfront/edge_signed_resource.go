package cloudfront

import (
	"net/http"
	"slices"
	"strings"
)

// The rules below follow the Resource of a policy statement in
// https://docs.aws.amazon.com/AmazonCloudFront/latest/DeveloperGuide/private-content-creating-signed-url-custom-policy.html

// viewerURL is a URL under which a signer may name a requested object. The
// path and the query are as sent, without decoding.
type viewerURL struct{ scheme, host, path, query string }

func (u viewerURL) String() string {
	s := u.scheme + "://" + u.host + u.path
	if u.query != "" {
		s += "?" + u.query
	}

	return s
}

// viewerURLs returns the URLs that name r's object: the one requested from
// kumo, and those on the distribution's domain name and aliases, where
// CloudFront would serve it and kumo does not. signedURL marks a request whose
// query string carries the signature, which is not part of the URL.
func viewerURLs(r *http.Request, dist *Distribution, signedURL bool) []viewerURL {
	query := r.URL.RawQuery
	if signedURL {
		query = filterQuery(query, func(name string) bool { return !slices.Contains(signedURLParams, name) })
	}

	scheme := schemeHTTPS
	if r.TLS == nil {
		scheme = schemeHTTP
	}

	// /kumo/cdn/{distributionId}/{path...}
	path := "/"
	if parts := strings.SplitN(r.URL.EscapedPath(), "/", 5); len(parts) == 5 {
		path += parts[4]
	}

	hosts := []string{dist.DomainName}
	if config := dist.DistributionConfig; config != nil && config.Aliases != nil {
		hosts = append(hosts, config.Aliases.Items...)
	}

	urls := make([]viewerURL, 1, 1+2*len(hosts))
	urls[0] = viewerURL{scheme, r.Host, r.URL.EscapedPath(), query}

	for _, host := range hosts {
		urls = append(urls, viewerURL{schemeHTTPS, host, path, query}, viewerURL{schemeHTTP, host, path, query})
	}

	return urls
}

// resourceMatches reports whether a custom policy's Resource covers u. Its *
// and ? apply within the protocol, the domain, the path or the query string,
// except that a trailing * also covers what follows.
func resourceMatches(resource string, u viewerURL) bool {
	scheme, rest, ok := strings.Cut(resource, "://")
	if !ok {
		// Without a protocol the resource starts with a * in the domain.
		if !strings.HasPrefix(resource, "*") {
			return false
		}

		scheme, rest = "*", resource
	}

	if !matchPathPattern(scheme, u.scheme) {
		return false
	}

	host, tail, hasPath := strings.Cut(rest, "/")
	if !matchPathPattern(host, u.host) {
		return false
	}

	if !hasPath {
		return strings.HasSuffix(host, "*") || u.path == "/" && u.query == ""
	}

	return resourcePathMatches(tail, strings.TrimPrefix(u.path, "/"), u.query)
}

// resourcePathMatches matches the part of a Resource after the domain. The ?
// that separates its path from its query string is written like the wildcard,
// so each one is tried as the separator.
func resourcePathMatches(pattern, path, query string) bool {
	if (query == "" || strings.HasSuffix(pattern, "*")) && matchPathPattern(pattern, path) {
		return true
	}

	if query == "" {
		return false
	}

	for i := range len(pattern) {
		if pattern[i] == '?' && matchPathPattern(pattern[:i], path) && matchPathPattern(pattern[i+1:], query) {
			return true
		}
	}

	return false
}
