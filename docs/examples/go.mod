// Module github.com/go-openapi/go-yaml/docs/examples holds the recipes on the
// documentation site. It is a module of its own so that nothing it imports
// reaches a go-yaml consumer.
module github.com/go-openapi/go-yaml/docs/examples

go 1.26.0

replace github.com/go-openapi/go-yaml => ../..

require github.com/go-openapi/go-yaml v0.2.0

require (
	github.com/go-openapi/core/json v0.0.6 // indirect
	github.com/go-openapi/swag/conv v0.33.0 // indirect
	github.com/go-openapi/swag/pools v0.33.0 // indirect
)
