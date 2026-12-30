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

// Digests of the actual v1 exports from RC1, including every label, text
// and canonical WAV. Never infer ownership from a title or a '+' suffix.
var previousStock = map[string]string{
	supportPack: "1be8735742fe2ecee2222b803e43f800b3f8b99f171d89fa27812234af1d0496",
	corePack:    "ccd4e32a14aebfa84410946317747dfd5b0f3505f26f1814a978d30d80b242c0",
}
