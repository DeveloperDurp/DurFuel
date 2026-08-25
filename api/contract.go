package api

import (
	_ "embed"

	"github.com/getkin/kin-openapi/openapi3"
)

//go:embed openapi.yaml
var contract []byte

// Contract parses the repository-owned OpenAPI document.
func Contract() (*openapi3.T, error) {
	return openapi3.NewLoader().LoadFromData(contract)
}

// ContractBytes returns the exact repository-owned document served to developers.
func ContractBytes() []byte { return append([]byte(nil), contract...) }
