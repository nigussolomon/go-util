package gopipe

import (
	"fmt"
	"net/http"
)

func hasGroupStage(p Pipeline) bool {
	for _, stage := range p.Stages {
		if stage.Type == "group" {
			return true
		}
	}
	return false
}

var knownStageTypes = map[string]bool{
	"anonymize": true, "filter": true, "dedupe": true,
	"sort": true, "group": true, "derive": true, "select": true,
}

func validatePipeline(def PipeDefinition, schemaByName map[string]Field, localNames map[string]bool) error {
	known := map[string]bool{}
	for _, f := range def.Schema.Fields {
		known[f.Name] = true
	}
	for i, stage := range def.Pipeline.Stages {
		if !knownStageTypes[stage.Type] {
			return keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{
				"reason": "unknown pipeline stage", "stage": stage.Type,
			})
		}
		checkFields := func(refs FieldRef) error {
			for _, name := range refs {
				if !known[name] {
					return keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{
						"reason": "stage field not in schema", "stage": stage.Type, "field": name,
					})
				}
			}
			return nil
		}
		switch stage.Type {
		case "anonymize":
			if len(stage.Fields) == 0 {
				return keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": "anonymize requires fields"})
			}
			for _, f := range stage.Fields {
				if !known[f.Name] {
					return keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": "anonymize field not in schema", "field": f.Name})
				}
				switch f.Strategy {
				case "hash", "mask", "generalize", "tokenize", "suppress":
				default:
					return keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": "unknown anonymize strategy", "strategy": f.Strategy})
				}
			}
		case "dedupe":
			if err := checkFields(stage.Key); err != nil {
				return err
			}
		case "sort":
			if err := checkFields(stage.By); err != nil {
				return err
			}
		case "group":
			if len(stage.By) == 0 {
				return keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": "group requires by"})
			}
			if err := checkFields(stage.By); err != nil {
				return err
			}
			if len(stage.Aggregates) == 0 {
				return keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": "group requires aggregates"})
			}
			for _, agg := range stage.Aggregates {
				if agg.Name == "" || !isValidIdentifier(agg.Name) {
					return keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": "invalid aggregate name", "name": agg.Name})
				}
				switch agg.Op {
				case "count", "sum", "avg", "min", "max", "first", "last", "collect", "count_distinct":
				default:
					return keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": "unknown aggregate op", "op": agg.Op})
				}
				if agg.Op != "count" && agg.Field != "" && !known[agg.Field] {
					return keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": "aggregate field not in schema", "field": agg.Field})
				}
			}
			// Aggregated names become available to later stages and mapping.
			for _, agg := range stage.Aggregates {
				known[agg.Name] = true
			}
		case "derive":
			if stage.Name == "" || !isValidIdentifier(stage.Name) {
				return keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": "derive requires a valid name"})
			}
			if err := validateExpression(stage.Expression, known); err != nil {
				return keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": "invalid derive expression", "error": err.Error()})
			}
			known[stage.Name] = true
		case "filter":
			if err := validateExpression(stage.Where, known); err != nil {
				return keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": "invalid filter expression", "error": err.Error()})
			}
		case "select":
			if err := checkFields(stage.Select); err != nil {
				return err
			}
		}
		// Keep the compiler honest about the loop index being used for messages.
		_ = fmt.Sprint(i)
	}
	return nil
}
