package validate

import (
	"fmt"
	"reflect"
	"strings"

	"github.com/intentd/jig/pkg/spec"
	"github.com/intentd/tools/assert"
)

var extractorType = reflect.TypeOf(assert.Extractor{})

// extractors checks every extractor in the jig's steps, checks, onFailure
// and finally: one of jsonPath, jq, yq and countLines at most, and
// countLines patterns that compile. Each error names where it is, as the
// file writes it.
func extractors(d *spec.Declaration) []error {
	var errs []error
	walkExtractors(reflect.ValueOf(d.Steps), "steps", &errs)
	walkExtractors(reflect.ValueOf(d.Checks), "checks", &errs)
	walkExtractors(reflect.ValueOf(d.OnFailure), "onFailure", &errs)
	walkExtractors(reflect.ValueOf(d.Finally), "finally", &errs)
	return errs
}

// walkExtractors visits v, at path, and every value inside it.
func walkExtractors(v reflect.Value, path string, errs *[]error) {
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		if !v.IsNil() {
			walkExtractors(v.Elem(), path, errs)
		}
	case reflect.Slice, reflect.Array:
		for i := range v.Len() {
			walkExtractors(v.Index(i), fmt.Sprintf("%s[%d]", path, i), errs)
		}
	case reflect.Map:
		for _, k := range v.MapKeys() {
			walkExtractors(v.MapIndex(k), fmt.Sprintf("%s.%v", path, k), errs)
		}
	case reflect.Struct:
		if v.Type() == extractorType {
			if err := v.Interface().(assert.Extractor).Validate(); err != nil {
				*errs = append(*errs, fmt.Errorf("%s: %w", path, err))
			}
			return
		}
		t := v.Type()
		for i := range t.NumField() {
			f := t.Field(i)
			if !f.IsExported() {
				continue
			}
			name, _, _ := strings.Cut(f.Tag.Get("yaml"), ",")
			switch {
			case name == "-":
				continue
			case name == "": // inline: same place in the file
				walkExtractors(v.Field(i), path, errs)
			default:
				walkExtractors(v.Field(i), path+"."+name, errs)
			}
		}
	}
}
