package draft

import "encoding/json"

// Sheet is one drawing as a person types it in; schema/draft.schema.json describes it.
type sheet struct {
	Drawing struct {
		Number   string `json:"number"`
		Revision string `json:"revision"`
		Issued   string `json:"issued"`
	} `json:"drawing"`
	Sizes     string     `json:"sizes"`
	Heights   string     `json:"heights"`
	Plaster   float64    `json:"plaster"`
	Sigma     *float64   `json:"sigma"`
	Tolerance *float64   `json:"tolerance"`
	Chains    []chain    `json:"chains"`
	Walls     []wallKind `json:"walls"`
	Storeys   []storey   `json:"storeys"`
	Questions []string   `json:"questions"`
}

type chain struct {
	Axis   string    `json:"axis"`
	Marks  []*string `json:"marks"`
	Values []float64 `json:"values"`
	Total  *float64  `json:"total"`
	From   float64   `json:"from"`
	Stated []int     `json:"stated"` // which values, from 1, a person has said
}

type wallKind struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Thickness   float64  `json:"thickness"`
	Type        string   `json:"type"`
	LoadBearing *bool    `json:"load_bearing"`
	Material    string   `json:"material"`
	Plaster     *float64 `json:"plaster"`
	Outside     *float64 `json:"outside"`
	Top         string   `json:"top"`
	Layers      []layer  `json:"layers"`
	Stated      []string `json:"stated"`
}

type layer struct {
	Function  string  `json:"function"`
	Material  string  `json:"material"`
	Thickness float64 `json:"thickness"`
}

// place is a mark, a mark with an offset (K+500) or a number.
type place struct {
	text   string
	number float64
}

func (p *place) UnmarshalJSON(data []byte) error {
	if len(data) > 0 && data[0] == '"' {
		return json.Unmarshal(data, &p.text)
	}
	return json.Unmarshal(data, &p.number)
}

type outline struct {
	Box     []place    `json:"box"`
	Corners [][2]place `json:"corners"`
}

type room struct {
	outline
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Type        string   `json:"type"`
	Use         string   `json:"use"`
	ClearHeight *float64 `json:"clear_height"`
	Ceiling     string   `json:"ceiling"`
	Floor       string   `json:"floor"` // its covering
	Stated      []string `json:"stated"`
}

type opening struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Type    string   `json:"type"`
	Room    string   `json:"room"`
	To      string   `json:"to"`
	Side    string   `json:"side"`
	Span    [2]place `json:"span"`
	Height  float64  `json:"height"`
	Sill    *float64 `json:"sill"`
	Through []string `json:"through"`
	Opens   string   `json:"opens_into"` // room
	Hinge   *place   `json:"hinge"`      // one of the two places of the span
	Stated  []string `json:"stated"`
}

type storey struct {
	ID             string    `json:"id"`
	Name           string    `json:"name"`
	Elevation      float64   `json:"elevation"`
	FloorBuildUp   *float64  `json:"floor_build_up"`
	CeilingBuildUp *float64  `json:"ceiling_build_up"`
	SlabThickness  *float64  `json:"slab_thickness"`
	ClearHeight    *float64  `json:"clear_height"`
	Stated         []string  `json:"stated"`
	Outline        *outline  `json:"outline"`
	Rooms          []room    `json:"rooms"`
	Openings       []opening `json:"openings"`
}
