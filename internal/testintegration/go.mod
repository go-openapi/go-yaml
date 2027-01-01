module github.com/go-openapi/go-yaml/internal/testintegration

go 1.26.0

require (
	github.com/go-openapi/go-yaml v0.2.0
	github.com/go-openapi/jsonpointer v1.0.2
	github.com/go-openapi/testify/v2 v2.9.1
	github.com/go-playground/validator/v10 v10.30.3
	github.com/google/go-cmp v0.7.0
	go.yaml.in/yaml/v3 v3.0.6
	pgregory.net/rapid v1.3.0
	sigs.k8s.io/yaml v1.6.0
)

require (
	github.com/go-openapi/core/json v0.0.6 // indirect
	github.com/go-openapi/swag/conv v0.31.0 // indirect
	github.com/go-openapi/swag/pools v0.31.0 // indirect
)

require (
	github.com/gabriel-vasile/mimetype v1.4.15 // indirect
	github.com/go-openapi/conformance-suites v0.0.10
	github.com/go-openapi/conformance-suites/yaml/consensus v0.0.10
	github.com/go-openapi/conformance-suites/yaml/corpus v0.0.10
	github.com/go-openapi/conformance-suites/yaml/yamlgen v0.0.10
	github.com/go-playground/locales v0.14.1 // indirect
	github.com/go-playground/universal-translator v0.18.1 // indirect
	github.com/leodido/go-urn v1.5.0 // indirect
	golang.org/x/crypto v0.59.0 // indirect
	golang.org/x/sys v0.50.0 // indirect
	golang.org/x/text v0.44.0 // indirect
)

replace github.com/go-openapi/go-yaml => ../..
