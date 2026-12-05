// Package caselists holds the workspace navigation shared by the API and demo.
package caselists

import (
	_ "embed"
	"encoding/json"
)

//go:embed lists.json
var config []byte

type List struct {
	ID, Label, Group, Icon, Practice string
	Restricted                       bool
}

func (l List) Includes(practice string, confidential bool) bool {
	return (!l.Restricted || confidential) && (l.Practice == "" || l.Practice == practice)
}

var Lists = func() []List {
	var lists []List
	if err := json.Unmarshal(config, &lists); err != nil {
		panic(err)
	}
	return lists
}()
