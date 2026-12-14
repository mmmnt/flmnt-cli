package harness

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

// harnessSchema is mmmnt/flmnt's contracts/adrs/harness.schema.json, which validates the output of
// `docker compose config --format json` (FLMNT-ADR-013 N5, its rendered-form amendment).
//
//go:embed harness.schema.json
var harnessSchema string

// notYetReleased are the services harness.schema.json requires that no release ships yet, left out of `required` as
// flmnt's own harness_release.rs leaves them (NOT_YET): the probe waits on FLMNT-SPEC-HLT-002.
var notYetReleased = map[string]bool{"flmnt-probe": true}

// Schema is the schema a stacked result must satisfy; a test points it at a variant.
var Schema = releasedSchema(harnessSchema)

func releasedSchema(raw string) string {
	var schema map[string]any
	if err := json.Unmarshal([]byte(raw), &schema); err != nil {
		panic(err)
	}
	services := schema["properties"].(map[string]any)["services"].(map[string]any)
	kept := []any{}
	for _, name := range services["required"].([]any) {
		if !notYetReleased[name.(string)] {
			kept = append(kept, name)
		}
	}
	services["required"] = kept
	out, err := json.Marshal(schema)
	if err != nil {
		panic(err)
	}
	return string(out)
}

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
