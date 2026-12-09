package gopipe

import (
	"testing"

	goerror "github.com/nigussolomon/go-util/libs/go-error"
)

const validYAML = `
version: 1
name: accounts-pipe
source:
  type: rest
  auth:
    type: bearer
    ref: secret:TOKEN
  connection:
    baseUrl: https://api.example.com
  pull:
    resource: /accounts
    pagination: offset
schema:
  fields:
    - name: account_id
      type: string
      key: natural
    - name: balance
      type: decimal
      required: false
mapping:
  target:
    table: accounts
  identity:
    remote: account_id
    local: account_id
  fields:
    - remote: account_id
      local: account_id
      type: string
    - remote: balance
      local: balance
      type: decimal
policy:
  audit:
    hashIdentifiers: true
`

func mustParse(t *testing.T, doc string) PipeDefinition {
	t.Helper()
	def, err := ParseDefinition([]byte(doc))
	if err != nil {
		t.Fatalf("ParseDefinition(%q) unexpected error: %v", doc, err)
	}
	return def
}

func mustFail(t *testing.T, doc string) {
	t.Helper()
	_, err := ParseDefinition([]byte(doc))
	if err == nil {
		t.Fatalf("ParseDefinition(%q) expected error, got nil", doc)
	}
	if appErr, ok := goerror.As(err); !ok || appErr.Key != PipeConfigInvalid {
		t.Fatalf("expected key %q, got %v", PipeConfigInvalid, err)
	}
}

func TestParseValid(t *testing.T) {
	def := mustParse(t, validYAML)
	if def.Version != 1 || def.Name != "accounts-pipe" {
		t.Fatalf("unexpected parsed definition: %+v", def)
	}
}

func TestParseUnknownFieldRejected(t *testing.T) {
	doc := validYAML + "\nfoobar: oops\n"
	mustFail(t, doc)
}

func TestParseWrongVersion(t *testing.T) {
	mustFail(t, "version: 2\nname: x\nsource:\n  type: rest\n")
}

func TestValidateMissingName(t *testing.T) {
	mustFail(t, "version: 1\n")
}

func TestValidateUnknownSourceType(t *testing.T) {
	mustFail(t, `
version: 1
name: x
source:
  type: ftp
`)
}

func TestValidateRestMissingBaseURL(t *testing.T) {
	mustFail(t, `
version: 1
name: x
source:
  type: rest
  auth:
    type: bearer
    ref: secret:T
  pull:
    resource: /a
`)
}

func TestValidateRestMissingAuth(t *testing.T) {
	mustFail(t, `
version: 1
name: x
source:
  type: rest
  connection:
    baseUrl: https://x
  pull:
    resource: /a
`)
}

func TestValidateEmptySchema(t *testing.T) {
	mustFail(t, `
version: 1
name: x
source:
  type: rest
  auth: {type: bearer, ref: secret:T}
  connection: {baseUrl: https://x}
  pull: {resource: /a}
schema:
  fields: []
mapping:
  target: {table: t}
  identity: {remote: id, local: id}
  fields:
    - {remote: id, local: id, type: string}
`)
}

func TestValidateUnknownFieldType(t *testing.T) {
	mustFail(t, `
version: 1
name: x
source:
  type: rest
  auth: {type: bearer, ref: secret:T}
  connection: {baseUrl: https://x}
  pull: {resource: /a}
schema:
  fields:
    - {name: id, type: blob, key: natural}
mapping:
  target: {table: t}
  identity: {remote: id, local: id}
  fields:
    - {remote: id, local: id, type: string}
`)
}

func TestValidateNoNaturalKey(t *testing.T) {
	mustFail(t, `
version: 1
name: x
source:
  type: rest
  auth: {type: bearer, ref: secret:T}
  connection: {baseUrl: https://x}
  pull: {resource: /a}
schema:
  fields:
    - {name: id, type: string}
    - {name: id2, type: string}
mapping:
  target: {table: t}
  identity: {remote: id, local: id}
  fields:
    - {remote: id, local: id, type: string}
    - {remote: id2, local: id2, type: string}
`)
}

func TestValidateInvalidTableIdentifier(t *testing.T) {
	mustFail(t, `
version: 1
name: x
source:
  type: rest
  auth: {type: bearer, ref: secret:T}
  connection: {baseUrl: https://x}
  pull: {resource: /a}
schema:
  fields:
    - {name: id, type: string, key: natural}
mapping:
  target: {table: "acc; DROP TABLE x"}
  identity: {remote: id, local: id}
  fields:
    - {remote: id, local: id, type: string}
`)
}

func TestValidateIdentityNotNatural(t *testing.T) {
	mustFail(t, `
version: 1
name: x
source:
  type: rest
  auth: {type: bearer, ref: secret:T}
  connection: {baseUrl: https://x}
  pull: {resource: /a}
schema:
  fields:
    - {name: id, type: string, key: natural}
    - {name: other, type: string}
mapping:
  target: {table: t}
  identity: {remote: other, local: other}
  fields:
    - {remote: id, local: id, type: string}
    - {remote: other, local: other, type: string}
`)
}

func TestValidateIdentityLocalNotMapped(t *testing.T) {
	mustFail(t, `
version: 1
name: x
source:
  type: rest
  auth: {type: bearer, ref: secret:T}
  connection: {baseUrl: https://x}
  pull: {resource: /a}
schema:
  fields:
    - {name: id, type: string, key: natural}
mapping:
  target: {table: t}
  identity: {remote: id, local: notmapped}
  fields:
    - {remote: id, local: id, type: string}
`)
}

func TestValidateUnknownPagination(t *testing.T) {
	mustFail(t, `
version: 1
name: x
source:
  type: rest
  auth: {type: bearer, ref: secret:T}
  connection: {baseUrl: https://x}
  pull: {resource: /a, pagination: weird}
schema:
  fields:
    - {name: id, type: string, key: natural}
mapping:
  target: {table: t}
  identity: {remote: id, local: id}
  fields:
    - {remote: id, local: id, type: string}
`)
}

func TestValidateJSONAccepted(t *testing.T) {
	doc := `{"version":1,"name":"j","source":{"type":"rest","auth":{"type":"bearer","ref":"secret:T"},"connection":{"baseUrl":"https://x"},"pull":{"resource":"/a"}},"schema":{"fields":[{"name":"id","type":"string","key":"natural"}]},"mapping":{"target":{"table":"t"},"identity":{"remote":"id","local":"id"},"fields":[{"remote":"id","local":"id","type":"string"}]}}`
	mustParse(t, doc)
}
