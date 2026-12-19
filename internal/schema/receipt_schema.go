package schema

// receiptSchema is the JSON Schema (draft 2020-12) of the work-unit
// receipt document `jai_faust receipt verify` validates (T2). It stays honest
// with internal/receipt's strict parser: additionalProperties false at
// every level, schema is the constant version string, required fields are
// schema/task/proof, and proof status is the enum the parser implements.
// Rules the JSON Schema cannot express (the manifest cross-check: a
// declared command must record passed) are named in descriptions and
// carried by the violation registry, not faked here.
func receiptSchema() map[string]any {
	return map[string]any{
		"$schema":              "https://json-schema.org/draft/2020-12/schema",
		"title":                "faust-receipt.json",
		"type":                 "object",
		"additionalProperties": false,
		"description": "The work-unit receipt: the JSON document an agent fills at the end of a work unit and commits. " +
			"`jai_faust receipt verify` validates it strictly and cross-checks every proof entry whose command " +
			"jai_faust.yml declares (a key of commands): each must record status passed. It never executes anything " +
			"recorded in the receipt.",
		"required": []string{"schema", "task", "proof"},
		"properties": map[string]any{
			"schema": map[string]any{
				"const":       "faust/receipt/v1",
				"description": "The receipt contract version; this build serves faust/receipt/v1.",
			},
			"task": map[string]any{
				"type":        "string",
				"minLength":   1,
				"description": "What was done in the work unit.",
			},
			"changed": map[string]any{
				"type":        "array",
				"items":       map[string]any{"type": "string"},
				"description": "Files touched by the work unit.",
			},
			"proof": map[string]any{
				"type":        "array",
				"minItems":    1,
				"description": "Recorded verification results. Never re-executed by jai_faust: the results are validated, not re-run.",
				"items": map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"required":             []string{"command", "status"},
					"properties": map[string]any{
						"command": map[string]any{
							"type":        "string",
							"minLength":   1,
							"description": "The command key jai_faust.yml declares (build/test/lint/run/x-*) or a free-form command line; declared keys are cross-checked against this receipt.",
						},
						"status": map[string]any{
							"type":        "string",
							"enum":        []string{"passed", "failed", "skipped"},
							"description": "The recorded result. A declared command that records failed or skipped makes the receipt fail verification (proof_not_passed).",
						},
						"note": map[string]any{
							"type":        "string",
							"description": "Optional free text about the result.",
						},
					},
				},
			},
			"assumptions": map[string]any{
				"type":        "array",
				"items":       map[string]any{"type": "string"},
				"description": "Assumptions the work unit rests on.",
			},
			"open_loops": map[string]any{
				"type":        "array",
				"items":       map[string]any{"type": "string"},
				"description": "Loops left open by the work unit.",
			},
			"handoff": map[string]any{
				"type":        "array",
				"items":       map[string]any{"type": "string"},
				"description": "Obligations for the next session.",
			},
		},
	}
}
