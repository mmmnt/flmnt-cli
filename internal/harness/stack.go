package harness

import (
	"bytes"
	_ "embed"
	"fmt"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

// harnessSchema is mmmnt/flmnt's contracts/adrs/harness.schema.json, which validates the output of
// `docker compose config --format json` (FLMNT-ADR-013 N5, its rendered-form amendment).
//
//go:embed harness.schema.json
var harnessSchema string

// Schema is the schema a stacked result must satisfy; a test points it at a variant.
var Schema = harnessSchema

// SchemaRefusals are the reasons the schema refuses a rendered stack; none means it accepts it.
func SchemaRefusals(rendered []byte) ([]string, error) {
	doc, err := jsonschema.UnmarshalJSON(strings.NewReader(Schema))
	if err != nil {
		return nil, err
	}
	c := jsonschema.NewCompiler()
	if err := c.AddResource("harness.schema.json", doc); err != nil {
		return nil, err
	}
	sch, err := c.Compile("harness.schema.json")
	if err != nil {
		return nil, err
	}
	instance, err := jsonschema.UnmarshalJSON(bytes.NewReader(rendered))
	if err != nil {
		return nil, fmt.Errorf("the rendered stack is not json: %w", err)
	}
	if err := sch.Validate(instance); err != nil {
		return []string{"harness.schema.json refuses it: " + err.Error()}, nil
	}
	return nil, nil
}
