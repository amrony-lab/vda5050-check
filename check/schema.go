package check

import (
	"bytes"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"sort"
	"strings"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/santhosh-tekuri/jsonschema/v6/kind"
)

// The official VDA 5050 JSON schemas, copied unchanged from
// github.com/VDA5050/VDA5050 (release/2.0.0, release/2.1.0, release/3.0.1).
// See schemas/LICENSE-VDA5050.txt.
//
//go:embed schemas
var schemaFS embed.FS

// Versions lists the protocol versions with embedded schemas, oldest first.
func Versions() []string {
	entries, _ := fs.ReadDir(schemaFS, "schemas")
	var out []string
	for _, e := range entries {
		if e.IsDir() {
			out = append(out, e.Name())
		}
	}
	sort.Strings(out)
	return out
}

// Topics lists the topics a version has a schema for.
func Topics(version string) []string {
	entries, err := fs.ReadDir(schemaFS, path.Join("schemas", version))
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".json") {
			out = append(out, strings.TrimSuffix(e.Name(), ".json"))
		}
	}
	return out
}

var (
	compileMu sync.Mutex
	compiled  = map[string]*jsonschema.Schema{}
)

// closeSchema forbids fields the schema does not name, in place. The
// official schemas allow any extra field, so a typo ("sequenceID") or a
// field from another version ("maxSpeed" sent to a 3.0 robot) passes them
// silently; the closed copy is used only to report those as warnings.
func closeSchema(v any) {
	switch n := v.(type) {
	case map[string]any:
		for k, child := range n {
			if k == "if" || k == "then" || k == "else" {
				continue // closing a branch would refuse the parent's fields
			}
			closeSchema(child)
		}
		if _, ok := n["properties"]; !ok {
			return
		}
		if _, ok := n["additionalProperties"]; ok {
			return
		}
		if _, ok := n["allOf"]; ok {
			n["unevaluatedProperties"] = false
		} else {
			n["additionalProperties"] = false
		}
	case []any:
		for _, child := range n {
			closeSchema(child)
		}
	}
}

func schemaFor(version, topic string, closed bool) (*jsonschema.Schema, error) {
	key := version + "/" + topic
	if closed {
		key += "+closed"
	}
	compileMu.Lock()
	defer compileMu.Unlock()
	if s, ok := compiled[key]; ok {
		return s, nil
	}
	raw, err := schemaFS.ReadFile(path.Join("schemas", version, topic+".json"))
	if err != nil {
		return nil, fmt.Errorf("no %s schema for VDA 5050 %s (have: %s)", topic, version, strings.Join(Topics(version), ", "))
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("embedded schema %s: %w", key, err)
	}
	if closed {
		closeSchema(doc)
	}
	c := jsonschema.NewCompiler()
	c.AssertFormat()
	url := "vda5050:///" + key + ".json"
	if err := c.AddResource(url, doc); err != nil {
		return nil, err
	}
	s, err := c.Compile(url)
	if err != nil {
		return nil, fmt.Errorf("compile %s: %w", key, err)
	}
	compiled[key] = s
	return s, nil
}

// validateSchema returns one finding per leaf schema error, then one
// warning per field the schema does not name.
func validateSchema(version, topic string, doc any) ([]Finding, error) {
	out, err := leafErrors(version, topic, false, doc, func(*jsonschema.ValidationError) (Finding, bool) {
		return Finding{Level: Error, Rule: "schema"}, true
	})
	if err != nil {
		return nil, err
	}
	extra, err := leafErrors(version, topic, true, doc, func(e *jsonschema.ValidationError) (Finding, bool) {
		switch k := e.ErrorKind.(type) {
		case *kind.AdditionalProperties:
			return unknownField(version, k.Properties), true
		case *kind.FalseSchema:
			// unevaluatedProperties (zoneSet's conditional zones) reports
			// each extra field as a false schema at the field itself.
			loc := e.InstanceLocation
			if len(loc) == 0 {
				return Finding{}, false
			}
			e.InstanceLocation = loc[:len(loc)-1]
			return unknownField(version, loc[len(loc)-1:]), true
		}
		return Finding{}, false
	})
	if err != nil {
		return nil, err
	}
	return append(out, extra...), nil
}

func leafErrors(version, topic string, closed bool, doc any, keep func(*jsonschema.ValidationError) (Finding, bool)) ([]Finding, error) {
	s, err := schemaFor(version, topic, closed)
	if err != nil {
		return nil, err
	}
	err = s.Validate(doc)
	if err == nil {
		return nil, nil
	}
	var ve *jsonschema.ValidationError
	if !errors.As(err, &ve) {
		return nil, err
	}
	var out []Finding
	var walk func(e *jsonschema.ValidationError)
	walk = func(e *jsonschema.ValidationError) {
		if len(e.Causes) > 0 {
			for _, c := range e.Causes {
				walk(c)
			}
			return
		}
		f, ok := keep(e)
		if !ok {
			return
		}
		f.Path = pointer(e.InstanceLocation)
		if f.Message == "" {
			f.Message = e.ErrorKind.LocalizedString(printer)
		}
		out = append(out, f)
	}
	walk(ve)
	return out, nil
}

func pointer(loc []string) string {
	if len(loc) == 0 {
		return "/"
	}
	return "/" + strings.Join(loc, "/")
}

func unknownField(version string, names []string) Finding {
	return Finding{Level: Warning, Rule: "schema.unknownField",
		Message: fmt.Sprintf("not a VDA 5050 %s field: %s (typo, or a field from another version?)", version, strings.Join(names, ", "))}
}
