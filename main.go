// Command etna runs the personal finance app.
package main

import (
	"github.com/davecgh/go-spew/spew"

	"github.com/andresbott/etna/app/cmd"
)

func main() {
	cmd.Execute()
}

var _ = spew.Dump
