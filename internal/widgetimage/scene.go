package widgetimage

type scene struct {
	W     float64 `json:"w"`
	H     float64 `json:"h"`
	Fill  string  `json:"fill"`
	Nodes []node  `json:"nodes"`
}

type picture struct {
	Src  string  `json:"src"`
	FX   float64 `json:"fx"`
	FY   float64 `json:"fy"`
	Zoom float64 `json:"zoom"`
	X    float64 `json:"x"`
	Y    float64 `json:"y"`
	W    float64 `json:"w"`
	H    float64 `json:"h"`
}

type shape struct {
	D       string    `json:"d"`
	Fill    string    `json:"fill"`
	Stroke  string    `json:"stroke"`
	Width   float64   `json:"width"`
	Dash    []float64 `json:"dash"`
	Opacity *float64  `json:"opacity"`
	EvenOdd bool      `json:"evenOdd"`
}

type node struct {
	Kind string  `json:"kind"`
	X    float64 `json:"x"`
	Y    float64 `json:"y"`
	W    float64 `json:"w"`
	H    float64 `json:"h"`

	Value   string  `json:"value"`
	Size    float64 `json:"size"`
	Line    float64 `json:"line"`
	Weight  int     `json:"weight"`
	Track   float64 `json:"track"`
	Color   string  `json:"color"`
	Lines   int     `json:"lines"`
	Align   string  `json:"align"`
	Tabular bool    `json:"tabular"`

	R      float64 `json:"r"`
	Fill   string  `json:"fill"`
	Border string  `json:"border"`

	VW     float64 `json:"vw"`
	VH     float64 `json:"vh"`
	Crisp  bool    `json:"crisp"`
	Turn   float64 `json:"turn"`
	Shapes []shape `json:"shapes"`

	Dim     float64  `json:"dim"`
	Alpha   float64  `json:"alpha"`
	Picture *picture `json:"picture"`
	Behind  *picture `json:"behind"`

	Nodes []node `json:"nodes"`
}
