package main

import (
	"bytes"
	"encoding/json"
	"fmt"
)

// Independent of the library format and build number. Do not bring back
// deliberately deleted packs every time a user restarts the app.
const stockVersion = 2

func fillStockAudio(path string, r *Ring) error {
	files, err := builtins.ReadDir(path)
	if err != nil {
		return err
	}
	if len(files) != len(r.Items) {
		return fmt.Errorf("%s: expected %d clips, got %d", path, len(r.Items), len(files))
	}
	for i, f := range files {
		b, err := builtins.ReadFile(path + "/" + f.Name())
		if err != nil {
			return err
		}
		r.Items[i].Sound = b
	}
	return nil
}

// The pack manifest holds the labels and bindings. WAVs follow the same
// order as the items and are already in the canonical format.
func readStockPack(id string) (Profile, error) {
	var p Profile
	data, err := builtins.ReadFile("packs/" + id + "/pack.json")
	if err != nil {
		return p, err
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err = endJSON(d, d.Decode(&p)); err != nil {
		return p, err
	}
	if len(p.Wheels) != 4 || p.Wheels[1].Kind != "sound" || p.Wheels[3].Kind != "sound" {
		return p, fmt.Errorf("invalid stock manifest: %s", id)
	}
	for i, group := range []string{"audio", "reactions"} {
		if err = fillStockAudio("packs/"+id+"/"+group, &p.Wheels[1+i*2]); err != nil {
			return p, err
		}
	}
	return p, nil
}

const retiredHelpdesk = "helpdesk"

// Exact v1 exports, RC1 followed by Build 27 where applicable.
var previousStock = map[string][]string{
	"support":       {"1be8735742fe2ecee2222b803e43f800b3f8b99f171d89fa27812234af1d0496", "6eae140e3c0e3bedf22a06a2860ab532b32fa1cbf3af26550e2afc386bed24ec"},
	"core":          {"ccd4e32a14aebfa84410946317747dfd5b0f3505f26f1814a978d30d80b242c0", "9102277c764b282e6e67bd45ecd6a4ba1eef78f9127e3d679d3223bac91fd193"},
	"matchday":      {"88653070546af8bfc7e1e56f293b5ba659ffa11178d54b050750c586cc0dbb7d"},
	retiredHelpdesk: {"9050451759894eee30c34d4e33b913e0bd427475a50636107d7f396b8ec81739"},
}
