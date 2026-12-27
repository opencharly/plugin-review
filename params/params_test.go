package params

import (
	"flag"
	"testing"

	"github.com/opencharly/sdk/plugintest"
)

var update = flag.Bool("update", false, "write cue_types_gen.go from the schema")

func TestTheGoTypesAreGeneratedFromTheSchema(t *testing.T) {
	plugintest.Params(t, "../schema", "cue_types_gen.go", *update)
}
