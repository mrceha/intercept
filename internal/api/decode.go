package api

import (
	"encoding/base64"
	"encoding/hex"
	"net/url"
)

// decode performs encoding/decoding operations.
func decode(input, operation string) string {
	switch operation {
	case "base64_decode":
		b, err := base64.StdEncoding.DecodeString(input)
		if err != nil {
			// Try URL-safe base64
			b, err = base64.URLEncoding.DecodeString(input)
			if err != nil {
				return "Error: invalid base64"
			}
		}
		return string(b)

	case "base64_encode":
		return base64.StdEncoding.EncodeToString([]byte(input))

	case "url_decode":
		decoded, err := url.QueryUnescape(input)
		if err != nil {
			return "Error: invalid URL encoding"
		}
		return decoded

	case "url_encode":
		return url.QueryEscape(input)

	case "hex_decode":
		b, err := hex.DecodeString(input)
		if err != nil {
			return "Error: invalid hex"
		}
		return string(b)

	case "hex_encode":
		return hex.EncodeToString([]byte(input))

	default:
		return "Error: unknown operation"
	}
}
