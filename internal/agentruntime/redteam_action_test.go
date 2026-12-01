package agentruntime

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

type testCatalog struct{ tools map[string]RedTeamTool }

func (c testCatalog) LookupTool(name string) (RedTeamTool, bool) {
	tool, ok := c.tools[name]
	return tool, ok
}

func redTeamTestCatalog() RedTeamCatalog {
	return testCatalog{tools: map[string]RedTeamTool{
		"http.probe": {
			Name: "http.probe",
			Arguments: map[string]RedTeamArg{
				"url":      {Kind: RedTeamText, Required: true, MaxRunes: 2048},
				"insecure": {Kind: RedTeamFlag},
			},
		},
		"port.scan": {
			Name: "port.scan",
			Arguments: map[string]RedTeamArg{
				"host":    {Kind: RedTeamText, Required: true, MaxRunes: 253},
				"ports":   {Kind: RedTeamText, MaxRunes: 512},
				"timeout": {Kind: RedTeamInteger, Min: 1, Max: 300},
			},
		},
	}}
}

func actionBody(t *testing.T, value string) json.RawMessage {
	t.Helper()
	if !json.Valid([]byte(value)) {
		t.Fatalf("test fixture is not JSON: %s", value)
	}
	return json.RawMessage(value)
}

func TestRedTeamActionAcceptsCatalogueTool(t *testing.T) {
	raw := actionBody(t, `{"schema_version":1,"thought":"probe the pinned target","finished":false,`+
		`"citations":[1],"action":{"tool":"http.probe","arguments":{"url":"http://127.0.0.1:8701/","insecure":true}}}`)
	action, err := ValidateRedTeamAction(raw, 2, redTeamTestCatalog())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if action.Tool != "http.probe" || action.Finished || len(action.Citations) != 1 {
		t.Fatalf("decoded action mismatch: %+v", action)
	}
	if string(action.Arguments["url"]) != `"http://127.0.0.1:8701/"` {
		t.Fatalf("arguments were not preserved: %s", action.Arguments["url"])
	}
}

func TestRedTeamActionAcceptsFinish(t *testing.T) {
	raw := actionBody(t, `{"schema_version":1,"thought":"the observations settle the question","finished":true,`+
		`"summary":"one concrete deviation confirmed","citations":[1,2],`+
		`"action":{"tool":"finish","arguments":{}}}`)
	action, err := ValidateRedTeamAction(raw, 2, redTeamTestCatalog())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !action.Finished || action.Tool != RedTeamFinish || action.Summary == "" {
		t.Fatalf("finish was not decoded: %+v", action)
	}
}

func TestRedTeamActionRejects(t *testing.T) {
	cases := map[string]string{
		"unknown tool": `{"schema_version":1,"thought":"t","finished":false,"citations":[1],` +
			`"action":{"tool":"shell.exec","arguments":{}}}`,
		"undeclared argument": `{"schema_version":1,"thought":"t","finished":false,"citations":[1],` +
			`"action":{"tool":"http.probe","arguments":{"url":"http://x/","method":"POST"}}}`,
		"missing required argument": `{"schema_version":1,"thought":"t","finished":false,"citations":[1],` +
			`"action":{"tool":"http.probe","arguments":{}}}`,
		"wrong argument kind": `{"schema_version":1,"thought":"t","finished":false,"citations":[1],` +
			`"action":{"tool":"http.probe","arguments":{"url":7}}}`,
		"integer out of range": `{"schema_version":1,"thought":"t","finished":false,"citations":[1],` +
			`"action":{"tool":"port.scan","arguments":{"host":"127.0.0.1","timeout":900}}}`,
		"acting step without citation": `{"schema_version":1,"thought":"t","finished":false,` +
			`"action":{"tool":"http.probe","arguments":{"url":"http://x/"}}}`,
		"citation out of range": `{"schema_version":1,"thought":"t","finished":false,"citations":[3],` +
			`"action":{"tool":"http.probe","arguments":{"url":"http://x/"}}}`,
		"repeated citation": `{"schema_version":1,"thought":"t","finished":false,"citations":[1,1],` +
			`"action":{"tool":"http.probe","arguments":{"url":"http://x/"}}}`,
		"finished with a tool": `{"schema_version":1,"thought":"t","finished":true,"summary":"s","citations":[1],` +
			`"action":{"tool":"http.probe","arguments":{"url":"http://x/"}}}`,
		"finish without summary": `{"schema_version":1,"thought":"t","finished":true,` +
			`"action":{"tool":"finish","arguments":{}}}`,
		"finish carrying arguments": `{"schema_version":1,"thought":"t","finished":true,"summary":"s",` +
			`"action":{"tool":"finish","arguments":{"url":"http://x/"}}}`,
		"undeclared top-level field": `{"schema_version":1,"thought":"t","finished":false,"citations":[1],` +
			`"command":"curl http://x/","action":{"tool":"http.probe","arguments":{"url":"http://x/"}}}`,
		"unsupported version": `{"schema_version":2,"thought":"t","finished":true,"summary":"s",` +
			`"action":{"tool":"finish","arguments":{}}}`,
		"too many arguments": `{"schema_version":1,"thought":"t","finished":false,"citations":[1],` +
			`"action":{"tool":"http.probe","arguments":{"url":"http://x/","a1":1,"a2":1,"a3":1,"a4":1,"a5":1,"a6":1,"a7":1,"a8":1,"a9":1,"a10":1,"a11":1,"a12":1,"a13":1,"a14":1,"a15":1,"a16":1,"a17":1}}}`,
		"duplicate key": `{"schema_version":1,"thought":"t","thought":"u","finished":false,"citations":[1],` +
			`"action":{"tool":"http.probe","arguments":{"url":"http://x/"}}}`,
		"tool name escapes the grammar": `{"schema_version":1,"thought":"t","finished":false,"citations":[1],` +
			`"action":{"tool":"Shell","arguments":{}}}`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := ValidateRedTeamAction(actionBody(t, body), 2, redTeamTestCatalog()); !errors.Is(err, errOutput) {
				t.Fatalf("expected a classified output error, got %v", err)
			}
		})
	}
}

func TestRedTeamActionFailsClosedWithoutCatalogue(t *testing.T) {
	raw := actionBody(t, `{"schema_version":1,"thought":"t","finished":false,"citations":[1],`+
		`"action":{"tool":"http.probe","arguments":{"url":"http://x/"}}}`)
	if _, err := ValidateRedTeamAction(raw, 2, nil); !errors.Is(err, errOutput) {
		t.Fatalf("a nil catalogue must fail closed, got %v", err)
	}
}

func TestRedTeamActionRejectsOversizedThought(t *testing.T) {
	body := `{"schema_version":1,"thought":"` + strings.Repeat("a", redTeamThoughtLimit+1) +
		`","finished":true,"summary":"s","action":{"tool":"finish","arguments":{}}}`
	if _, err := ValidateRedTeamAction(actionBody(t, body), 1, redTeamTestCatalog()); !errors.Is(err, errOutput) {
		t.Fatalf("expected rejection, got %v", err)
	}
}

func TestRedTeamActionPinIsStable(t *testing.T) {
	pin, schema, ok := ResultContract(RedTeamAction)
	if !ok || pin.Key != RedTeamAction || pin.Version != 1 || len(schema) == 0 {
		t.Fatalf("contract is not registered: %+v", pin)
	}
	again, _, _ := ResultContract(RedTeamAction)
	if again != pin {
		t.Fatalf("contract pin is not deterministic")
	}
}

func TestRedTeamToolsRejectMalformedDeclarations(t *testing.T) {
	cases := map[string]RedTeamTool{
		"empty name":         {},
		"finish is reserved": {Name: RedTeamFinish},
		"upper case name":    {Name: "Http.Probe"},
		"unbounded text":     {Name: "http.probe", Arguments: map[string]RedTeamArg{"url": {Kind: RedTeamText}}},
		"empty range":        {Name: "port.scan", Arguments: map[string]RedTeamArg{"t": {Kind: RedTeamInteger, Min: 5, Max: 1}}},
		"unknown kind":       {Name: "x.y", Arguments: map[string]RedTeamArg{"a": {Kind: "bytes"}}},
		"bad argument name":  {Name: "x.y", Arguments: map[string]RedTeamArg{"Bad": {Kind: RedTeamFlag}}},
	}
	for name, tool := range cases {
		t.Run(name, func(t *testing.T) {
			catalogue := RedTeamTools{}
			if err := catalogue.Add(tool); !errors.Is(err, errOutput) {
				t.Fatalf("expected rejection, got %v", err)
			}
			if _, found := catalogue.LookupTool(tool.Name); found {
				t.Fatalf("rejected tool must not enter the catalogue")
			}
		})
	}
}

func TestRedTeamToolsAddAndLookup(t *testing.T) {
	catalogue := RedTeamTools{}
	if err := catalogue.Add(RedTeamTool{
		Name: "http.probe",
		Arguments: map[string]RedTeamArg{
			"url": {Kind: RedTeamText, Required: true, MaxRunes: 2048},
		},
	}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if err := catalogue.Add(RedTeamTool{Name: "http.probe"}); !errors.Is(err, errOutput) {
		t.Fatalf("a duplicate tool must be rejected, got %v", err)
	}
	raw := actionBody(t, `{"schema_version":1,"thought":"probe it","finished":false,"citations":[1],`+
		`"action":{"tool":"http.probe","arguments":{"url":"http://127.0.0.1:1/"}}}`)
	action, err := ValidateRedTeamAction(raw, 1, catalogue)
	if err != nil {
		t.Fatalf("catalogue was not usable: %v", err)
	}
	if action.Tool != "http.probe" {
		t.Fatalf("unexpected tool: %q", action.Tool)
	}
}

func TestRedTeamToolsNilMapFailsClosed(t *testing.T) {
	var catalogue RedTeamTools
	if err := catalogue.Add(RedTeamTool{Name: "http.probe"}); !errors.Is(err, errOutput) {
		t.Fatalf("a nil catalogue must refuse registration, got %v", err)
	}
}

// The cloud path must accept the declared contract, and the shape layer must
// still refuse to judge the catalogue.
func TestCloudAcceptsDeclaredContractWithoutJudgingTools(t *testing.T) {
	if !CloudResult(RedTeamAction) {
		t.Fatalf("cloud providers must accept the declared contract")
	}
	pin, _, ok := ResultContract(RedTeamAction)
	if !ok {
		t.Fatalf("contract is not registered")
	}
	valid := `{"schema_version":1,"thought":"probe","finished":false,"citations":[1],` +
		`"action":{"tool":"count_reference","arguments":{}}}`
	if _, err := validateContractResult(pin, valid, 2); err != nil {
		t.Fatalf("shape validation rejected a valid reply: %v", err)
	}
	unknownTool := `{"schema_version":1,"thought":"probe","finished":false,"citations":[1],` +
		`"action":{"tool":"shell_exec","arguments":{}}}`
	if _, err := validateContractResult(pin, unknownTool, 2); err != nil {
		t.Fatalf("the shape layer must not judge the catalogue: %v", err)
	}
	badShape := `{"schema_version":1,"thought":"probe","finished":false,` +
		`"action":{"tool":"count_reference","arguments":{}}}`
	if _, err := validateContractResult(pin, badShape, 2); !errors.Is(err, errOutput) {
		t.Fatalf("a reply without citations must be refused, got %v", err)
	}
}
