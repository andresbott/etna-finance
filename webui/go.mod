// A module boundary, not a Go module anyone builds: it keeps webui/ out of the ./... of the main module. npm packages
// can ship Go sources (flatted, a dependency of ESLint, has webui/node_modules/flatted/golang/), which go test,
// golangci-lint and the coverage gate would otherwise build, lint and count as part of etna.
module github.com/andresbott/etna/webui

go 1.25.4
