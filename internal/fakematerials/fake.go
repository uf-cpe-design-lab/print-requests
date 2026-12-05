// Package fakematerials answers the routes of Prusa's Materials extension
// the module calls, from a fixed list, for tests and the portal preview.
package fakematerials

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/prusa3d/prusa-connect/sdk/routesapi"
)

// Spool is one spool in stock.
type Spool struct {
	Brand, Name, Type, Color string
}

// Caller answers GET /spools with one spool of each material.
type Caller struct {
	Spools []Spool
}

// Stock is a small stock of common materials.
func Stock() *Caller {
	return &Caller{Spools: []Spool{
		{"Prusament", "PLA Galaxy Black", "PLA", "#26262eff"},
		{"Prusament", "PLA Jet Black", "PLA", "#1c1c1cff"},
		{"Prusament", "PLA Prusa Orange", "PLA", "#fa6831ff"},
		{"Prusament", "PLA Pristine White", "PLA", "#f4f4f2ff"},
		{"Prusament", "PETG Clear", "PETG", "#e4e7e5ff"},
		{"Prusament", "TPU 95A Jet Black", "TPU", "#151515ff"},
	}}
}

// Call answers the spools; every other route is unknown.
func (c *Caller) Call(_ context.Context, p routesapi.CallParams) (routesapi.Response, error) {
	if p.Method != http.MethodGet || p.Path != "/spools" {
		return routesapi.Response{Status: http.StatusNotFound}, nil
	}

	rows := make([]map[string]any, 0, len(c.Spools))
	for i, s := range c.Spools {
		rows = append(rows, map[string]any{
			"id": i + 1, "material_uuid": strings.Repeat("0", 7) + string(rune('a'+i)) + "-0000-0000-0000-000000000000",
			"material_name": s.Name, "brand_name": s.Brand, "type": s.Type, "color_rgba": s.Color,
			"remaining_weight_g": 800.0, "archived_at": nil, "tool": nil,
		})
	}

	body, _ := json.Marshal(map[string]any{"spools": rows, "total": len(rows)})

	return routesapi.Response{Status: http.StatusOK, Body: body}, nil
}
