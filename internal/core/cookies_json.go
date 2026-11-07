package core

import (
	"encoding/json"
	"time"

	"github.com/tituscheng/webviewgo/internal/types"
)

type nativeCookie struct {
	Name     string  `json:"name"`
	Value    string  `json:"value"`
	Domain   string  `json:"domain"`
	Path     string  `json:"path"`
	Expires  float64 `json:"expires"`
	Secure   bool    `json:"secure"`
	HTTPOnly bool    `json:"httpOnly"`
	HostOnly bool    `json:"hostOnly"`
	SameSite int     `json:"sameSite"`
}

// decodeNativeCookies parses the JSON array produced by the macOS cookie pull.
func decodeNativeCookies(raw string) ([]types.Cookie, error) {
	if raw == "" {
		return []types.Cookie{}, nil
	}
	var rows []nativeCookie
	if err := json.Unmarshal([]byte(raw), &rows); err != nil {
		return nil, err
	}
	out := make([]types.Cookie, 0, len(rows))
	for _, row := range rows {
		if row.Name == "" {
			continue
		}
		c := types.Cookie{
			Name:     row.Name,
			Value:    row.Value,
			Domain:   row.Domain,
			Path:     row.Path,
			Secure:   row.Secure,
			HTTPOnly: row.HTTPOnly,
			HostOnly: row.HostOnly,
			SameSite: types.SameSite(row.SameSite),
		}
		if c.Path == "" {
			c.Path = "/"
		}
		if row.Expires > 0 {
			c.Expires = time.Unix(int64(row.Expires), 0).UTC()
		}
		out = append(out, c)
	}
	return out, nil
}
