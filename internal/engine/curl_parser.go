package engine

import (
	"encoding/base64"
	"fmt"
	"strings"
)

// Request describes the HTTP request to send.
type Request struct {
	Method  string
	URL     string
	Headers map[string]string
	Body    string
	// Optional: list of cookies in "k=v; k2=v2" format.
	Cookies string
	// FormFields are -F multipart fields.
	FormFields map[string]string
	// Insecure skips TLS verification.
	Insecure bool
	// Compressed sets Accept-Encoding: gzip,deflate.
	Compressed bool
}

// ParseCurl parses a curl command into a Request.
// Supports: -X/--request, -H/--header, -d/--data/--data-raw/--data-binary,
// -u/--user, -b/--cookie, -F/--form, -k/--insecure, --compressed.
func ParseCurl(input string) (*Request, error) {
	tokens, err := tokenize(input)
	if err != nil {
		return nil, err
	}
	if len(tokens) == 0 {
		return nil, fmt.Errorf("empty input")
	}
	if tokens[0] == "curl" {
		tokens = tokens[1:]
	}

	req := &Request{
		Method:     "GET",
		Headers:    map[string]string{},
		FormFields: map[string]string{},
	}

	for i := 0; i < len(tokens); i++ {
		t := tokens[i]
		switch {
		case t == "-X" || t == "--request":
			if i+1 >= len(tokens) {
				return nil, fmt.Errorf("missing value for %s", t)
			}
			i++
			req.Method = strings.ToUpper(tokens[i])
		case t == "-H" || t == "--header":
			if i+1 >= len(tokens) {
				return nil, fmt.Errorf("missing value for %s", t)
			}
			i++
			parts := strings.SplitN(tokens[i], ":", 2)
			if len(parts) == 2 {
				req.Headers[strings.TrimSpace(parts[0])] = strings.TrimSpace(parts[1])
			}
		case t == "-d" || t == "--data" || t == "--data-raw" || t == "--data-binary" || t == "--data-ascii":
			if i+1 >= len(tokens) {
				return nil, fmt.Errorf("missing value for %s", t)
			}
			i++
			if req.Body == "" {
				req.Body = tokens[i]
			} else {
				req.Body += "&" + tokens[i]
			}
			if req.Method == "GET" {
				req.Method = "POST"
			}
		case t == "-u" || t == "--user":
			if i+1 >= len(tokens) {
				return nil, fmt.Errorf("missing value for %s", t)
			}
			i++
			b := base64.StdEncoding.EncodeToString([]byte(tokens[i]))
			req.Headers["Authorization"] = "Basic " + b
		case t == "-b" || t == "--cookie":
			if i+1 >= len(tokens) {
				return nil, fmt.Errorf("missing value for %s", t)
			}
			i++
			req.Cookies = tokens[i]
		case t == "-F" || t == "--form":
			if i+1 >= len(tokens) {
				return nil, fmt.Errorf("missing value for %s", t)
			}
			i++
			parts := strings.SplitN(tokens[i], "=", 2)
			if len(parts) == 2 {
				req.FormFields[parts[0]] = parts[1]
			}
		case t == "-k" || t == "--insecure":
			req.Insecure = true
		case t == "--compressed":
			req.Compressed = true
		case t == "-A" || t == "--user-agent":
			if i+1 >= len(tokens) {
				return nil, fmt.Errorf("missing value for %s", t)
			}
			i++
			req.Headers["User-Agent"] = tokens[i]
		case t == "-e" || t == "--referer":
			if i+1 >= len(tokens) {
				return nil, fmt.Errorf("missing value for %s", t)
			}
			i++
			req.Headers["Referer"] = tokens[i]
		case t == "-L" || t == "--location" || t == "-s" || t == "--silent" ||
			t == "-v" || t == "--verbose" || t == "-i" || t == "--include" ||
			t == "-I" || t == "--head" || t == "-f" || t == "--fail" ||
			t == "-S" || t == "--show-error" || t == "-#" || t == "--progress-bar":
			// no-arg flags ignored
		case strings.HasPrefix(t, "-"):
			// unknown flag — skip its value if it looks like one
			if i+1 < len(tokens) && !strings.HasPrefix(tokens[i+1], "-") && !looksLikeURL(tokens[i+1]) {
				i++
			}
		default:
			if req.URL == "" && looksLikeURL(t) {
				req.URL = t
			}
		}
	}

	if req.URL == "" {
		// Last-ditch: maybe it was passed without scheme.
		for _, t := range tokens {
			if !strings.HasPrefix(t, "-") && (strings.Contains(t, ".") || strings.Contains(t, "/")) {
				if !strings.Contains(t, "://") {
					t = "https://" + t
				}
				req.URL = t
				break
			}
		}
	}
	if req.URL == "" {
		return nil, fmt.Errorf("could not find URL in curl command")
	}

	if req.Cookies != "" {
		if existing, ok := req.Headers["Cookie"]; ok {
			req.Headers["Cookie"] = existing + "; " + req.Cookies
		} else {
			req.Headers["Cookie"] = req.Cookies
		}
	}

	if req.Compressed {
		if _, ok := req.Headers["Accept-Encoding"]; !ok {
			req.Headers["Accept-Encoding"] = "gzip, deflate"
		}
	}

	if len(req.FormFields) > 0 && req.Body == "" {
		// Build a simple url-encoded body — not multipart for simplicity here.
		parts := []string{}
		for k, v := range req.FormFields {
			parts = append(parts, k+"="+v)
		}
		req.Body = strings.Join(parts, "&")
		if _, ok := req.Headers["Content-Type"]; !ok {
			req.Headers["Content-Type"] = "application/x-www-form-urlencoded"
		}
		if req.Method == "GET" {
			req.Method = "POST"
		}
	}

	return req, nil
}

// ParseRawHTTP parses a raw HTTP request (e.g. from browser dev tools "Copy as raw").
func ParseRawHTTP(input string) (*Request, error) {
	lines := strings.Split(strings.ReplaceAll(input, "\r\n", "\n"), "\n")
	if len(lines) == 0 {
		return nil, fmt.Errorf("empty input")
	}
	first := strings.Fields(lines[0])
	if len(first) < 2 {
		return nil, fmt.Errorf("invalid request line")
	}
	req := &Request{
		Method:  strings.ToUpper(first[0]),
		Headers: map[string]string{},
	}
	path := first[1]
	host := ""
	bodyStart := -1
	for i := 1; i < len(lines); i++ {
		l := lines[i]
		if l == "" {
			bodyStart = i + 1
			break
		}
		parts := strings.SplitN(l, ":", 2)
		if len(parts) != 2 {
			continue
		}
		k := strings.TrimSpace(parts[0])
		v := strings.TrimSpace(parts[1])
		req.Headers[k] = v
		if strings.EqualFold(k, "Host") {
			host = v
		}
	}
	if bodyStart > 0 && bodyStart < len(lines) {
		req.Body = strings.Join(lines[bodyStart:], "\n")
	}
	scheme := "https"
	if strings.HasPrefix(path, "http://") || strings.HasPrefix(path, "https://") {
		req.URL = path
	} else {
		if host == "" {
			return nil, fmt.Errorf("missing Host header")
		}
		req.URL = scheme + "://" + host + path
	}
	return req, nil
}

// ParseAny tries curl format first, then raw HTTP.
func ParseAny(input string) (*Request, error) {
	trimmed := strings.TrimSpace(input)
	if strings.HasPrefix(trimmed, "curl") {
		return ParseCurl(trimmed)
	}
	if isHTTPRequestLine(trimmed) {
		return ParseRawHTTP(trimmed)
	}
	// Default to curl if it has flags, raw HTTP otherwise.
	if strings.Contains(trimmed, "-H ") || strings.Contains(trimmed, "-X ") {
		return ParseCurl(trimmed)
	}
	return ParseCurl(trimmed)
}

func isHTTPRequestLine(s string) bool {
	first := strings.SplitN(s, "\n", 2)[0]
	parts := strings.Fields(first)
	if len(parts) < 2 {
		return false
	}
	switch strings.ToUpper(parts[0]) {
	case "GET", "POST", "PUT", "DELETE", "PATCH", "HEAD", "OPTIONS":
		return true
	}
	return false
}

func looksLikeURL(s string) bool {
	return strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://")
}

// tokenize splits a shell-like command line, honoring quotes and line
// continuations (\<newline>) and stripping surrounding quotes.
func tokenize(s string) ([]string, error) {
	// Collapse line continuations.
	s = strings.ReplaceAll(s, "\\\n", " ")
	s = strings.ReplaceAll(s, "\\\r\n", " ")

	var tokens []string
	var cur strings.Builder
	inSingle := false
	inDouble := false
	escape := false

	flush := func() {
		if cur.Len() > 0 {
			tokens = append(tokens, cur.String())
			cur.Reset()
		}
	}

	for i := 0; i < len(s); i++ {
		c := s[i]
		if escape {
			cur.WriteByte(c)
			escape = false
			continue
		}
		if c == '\\' && !inSingle {
			escape = true
			continue
		}
		if c == '\'' && !inDouble {
			inSingle = !inSingle
			continue
		}
		if c == '"' && !inSingle {
			inDouble = !inDouble
			continue
		}
		if (c == ' ' || c == '\t' || c == '\n' || c == '\r') && !inSingle && !inDouble {
			flush()
			continue
		}
		cur.WriteByte(c)
	}
	if inSingle || inDouble {
		return nil, fmt.Errorf("unterminated quote")
	}
	flush()
	return tokens, nil
}
