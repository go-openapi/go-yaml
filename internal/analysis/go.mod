// Module analysis measures the speed and the memory use of go-yaml.
//
// It is a separate module because it compares against go.yaml.in/yaml/v3, and the library must not depend on it.
module github.com/go-openapi/go-yaml/internal/analysis

go 1.26.0

require (
	github.com/go-openapi/go-yaml v0.2.1
	github.com/go-openapi/testify/v2 v2.9.2
	github.com/goccy/go-yaml v1.19.2
	go.yaml.in/yaml/v3 v3.0.6
)

require (
	github.com/go-openapi/core/json v0.0.6 // indirect
	github.com/go-openapi/swag/conv v0.33.0 // indirect
	github.com/go-openapi/swag/pools v0.33.0 // indirect
)

replace github.com/go-openapi/go-yaml => ../..
