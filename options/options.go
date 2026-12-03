package options

// Options represents command-line flags.
type Options struct {
	Format              string
	DumpHeader          bool
	DumpPayload         bool
	DumpAdaptationField bool
	DumpPsi             bool
	DumpPesHeader       bool
	DumpTimestamp       bool
	DumpPcrJitter       bool
	DumpBitrate         bool
	FailOnError         bool
	FailOn              []string
	ListPrograms        bool
	Program             int
	Offset              int64
	Limit               int64
	Output              string
	Count               int
	PacketSize          int
	RangeOffset         int64
	RangeLimit          int64
	Progress            string
	Capabilities        bool
	TextEncoding        string
}
