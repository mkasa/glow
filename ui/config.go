package ui

// Config contains TUI-specific configuration.
type Config struct {
	ShowAllFiles     bool
	ShowLineNumbers  bool
	Gopath           string `env:"GOPATH"`
	HomeDir          string `env:"HOME"`
	GlamourMaxWidth  uint
	GlamourStyle     string `env:"GLAMOUR_STYLE"`
	EnableMouse      bool
	PreserveNewLines bool

	// Working directory or file path
	Path string

	// For debugging the UI
	HighPerformancePager bool `env:"GLOW_HIGH_PERFORMANCE_PAGER" envDefault:"true"`
	GlamourEnabled       bool `env:"GLOW_ENABLE_GLAMOUR"         envDefault:"true"`

	// LLM translation (see internal/translate)
	LLMProvider     string `env:"GLOW_LLM_PROVIDER"`
	LLMModel        string `env:"GLOW_LLM_MODEL"`
	DestinationLang string `env:"GLOW_DESTINATION_LANG"`
	LLMBatchSize    int    `env:"GLOW_LLM_BATCH_SIZE" envDefault:"3"`
	LLMParallel     int    `env:"GLOW_LLM_PARALLEL"   envDefault:"4"`
}
