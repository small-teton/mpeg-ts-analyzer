package tsparser

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/small-teton/mpeg-ts-analyzer/v2/options"
)

// The ARIB SDT fixtures name two services in ARIB STD-B24 text on an ISDB-T
// original_network_id (tools/generate_arib_sdt).
var aribSdtFixtures = []struct {
	path string
	// flag selects the packet size of the generator: none, -m2ts or -trailer.
	flag string
}{
	{"../sample_data/diagnostics/sample_188byte_arib_sdt.ts", ""},
	{"../sample_data/diagnostics/sample_192byte_arib_sdt.ts", "-m2ts"},
	{"../sample_data/diagnostics/sample_204byte_arib_sdt.ts", "-trailer"},
}

// aribSdtServices are the services of the fixtures, decoded.
var aribSdtServices = []ReportService{
	{ServiceType: "0x01", ServiceTypeDescription: "digital television service", TextEncoding: "arib", ProviderName: "ARIB Test", Name: "試験ほうそうテレビ１"},
	{ServiceType: "0x01", ServiceTypeDescription: "digital television service", TextEncoding: "arib", ProviderName: "放送", Name: "ﾗｼﾞｵ🈑🅊𠮷い"},
}

func TestAribSdtFixtureGenerator(t *testing.T) {
	for _, fixture := range aribSdtFixtures {
		path := filepath.Join(t.TempDir(), "fixture.ts")
		args := []string{"run", "../tools/generate_arib_sdt", "-output", path}
		if fixture.flag != "" {
			args = append(args, fixture.flag)
		}
		if output, err := exec.Command("go", args...).CombinedOutput(); err != nil {
			t.Fatalf("generate fixture: %v\n%s", err, output)
		}
		generated, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		committed, err := os.ReadFile(fixture.path)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(generated, committed) {
			t.Errorf("%s does not match the generator output", fixture.path)
		}
	}
}

func TestAribSdtFixtures(t *testing.T) {
	for _, fixture := range aribSdtFixtures {
		// The program listing, in JSON and text.
		report := summary(t, fixture.path, options.Options{ListPrograms: true})
		if len(report.Programs) != 2 || report.Programs[0].Service == nil || *report.Programs[0].Service != aribSdtServices[0] ||
			report.Programs[1].Service == nil || *report.Programs[1].Service != aribSdtServices[1] {
			t.Errorf("%s: listing %s", fixture.path, toJSON(t, report.Programs))
		}
		text := captureStdout(t, func() {
			if err := ParseTsFile(fixture.path, options.Options{ListPrograms: true}); err != nil {
				t.Error(err)
			}
		})
		for _, line := range []string{
			`Service: name "試験ほうそうテレビ１", provider "ARIB Test", service_type 0x01 (digital television service)`,
			`Service: name "ﾗｼﾞｵ🈑🅊𠮷い", provider "放送", service_type 0x01 (digital television service)`,
		} {
			if !strings.Contains(text, line+"\n") {
				t.Errorf("%s: listing does not contain %q:\n%s", fixture.path, line, text)
			}
		}

		// The analysis of one program, and the analysis of every program.
		report = summary(t, fixture.path, options.Options{Program: 2})
		if report.Programs[0].Service == nil || *report.Programs[0].Service != aribSdtServices[1] {
			t.Errorf("%s: --program 2 %s", fixture.path, toJSON(t, report.Programs[0].Service))
		}
		analysis, err := decodeRangeAnalysis(t, fixture.path, options.Options{})
		if err != nil || len(analysis.Programs) != 2 || analysis.Programs[0].Service == nil || *analysis.Programs[0].Service != aribSdtServices[0] {
			t.Errorf("%s: analysis %v %s", fixture.path, err, toJSON(t, analysis.Programs))
		}

		// --text-encoding dvb reads the same bytes as DVB text: the escape
		// sequence is not a DVB character, so the name is reported in hex.
		report = summary(t, fixture.path, options.Options{ListPrograms: true, TextEncoding: "dvb"})
		if service := report.Programs[0].Service; service == nil || service.TextEncoding != "dvb" || service.NameHex != "3b6e3833dba6bda61b7cc6ecd30e31" {
			t.Errorf("%s: --text-encoding dvb %s", fixture.path, toJSON(t, service))
		}
	}
}
