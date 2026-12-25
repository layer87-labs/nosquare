package building

const radioPath = "model/radio.yaml"

// RadioLoss is what a kind of wall, opening or floor takes from a radio signal, or a single one. Somebody has entered
// it and said where it comes from; package radio says what the kinds are.
type RadioLoss struct {
	Barrier string  `json:"barrier"` // a kind such as wall/b-inner, or the id of one wall or opening
	Range   string  `json:"range"`   // 2.4, 5 or 6 GHz
	DB      float64 `json:"db"`
	Source  string  `json:"source"`
	Date    string  `json:"date,omitempty"`
}
