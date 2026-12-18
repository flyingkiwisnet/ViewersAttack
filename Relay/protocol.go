package main

import "encoding/json"

type object = map[string]any

type upload struct {
	decoded                      *preparedPixels
	ID, Width, Parent, FullBytes int
	Preload                      bool
	Compressed                   []byte
}
type frame struct {
	TerrainV4                                   bool
	snapshot                                    *snapshotInfo
	timing                                      frameTiming
	Ahead                                       []picture
	Adaptive                                    bool
	Armed                                       []int
	anchor                                      *stateBase
	deltaSaved                                  int
	binaryMedia                                 bool
	Immediate, PodsIncoming, PodsClosed         bool
	Sequence                                    uint64 `json:"-"`
	Game, Raid, Phase, ReleaseReason, Objective string
	Paused                                      bool
	Pawns                                       []pawn
	Uploads                                     []upload
	Retain                                      []int
	SoundUploads                                []struct {
		ID    int
		Audio []byte
	}
	KeepSounds  []int
	SampleMs    int64
	Report      *report
	Performance json.RawMessage
}
type report struct {
	Raid     string    `json:"raid"`
	Reason   *string   `json:"reason"`
	Outcomes []outcome `json:"outcomes"`
}
type outcome struct {
	ID         int    `json:"id"`
	Viewer     string `json:"viewer"`
	Pawn       string `json:"pawn"`
	Result     string `json:"result"`
	Health     string `json:"health"`
	Orders     int    `json:"orders"`
	Extraction string `json:"extraction"`
}
type pawn struct {
	fx        []byte // Private sorted (cell,gas,fire) records. Nil selects the original JSON path.
	Group     int    `json:"group,omitempty"`
	Preparing bool   `json:"preparing,omitempty"`
	Objective string `json:"objective,omitempty"`
	ID        int    `json:"id"`
	Name      string `json:"name"`
	Status    string `json:"status"`
	Ack       int    `json:"ack"`
	Result    string `json:"result"`
	// Forward the unmodified game scan, including new visual fields. Only decode
	// the subset needed for per-request media permissions.
	View  json.RawMessage `json:"view"`
	sight *scan
	parts *viewParts
}
type ability struct {
	Targets             []int
	Key, Mode, Disabled string
	Icon                int
}

func (p *pawn) accepts(o order) bool {
	if p != nil && p.sight != nil && p.sight.Airborne {
		return false
	}
	if o.Action != "cast" {
		return o.Ability == ""
	}
	if p == nil || p.sight == nil || o.Ability == "" || len(o.Ability) > 64 {
		return false
	}
	for _, a := range p.sight.Abilities {
		if a.Key != o.Ability || a.Disabled != "" {
			continue
		}
		switch a.Mode {
		case "self":
			return o.Target == 0 && o.X == 0 && o.Z == 0
		case "jump":
			return o.Target == 0 && (o.X != p.sight.X || o.Z != p.sight.Z) && p.sight.visible(o.X, o.Z)
		case "ground":
			return o.Target == 0 && p.sight.visible(o.X, o.Z)
		case "ally", "enemy", "animal":
			for _, c := range p.sight.Contacts {
				if c.ID == o.Target && o.Target != 0 {
					if a.Mode == "animal" {
						for _, id := range a.Targets {
							if id == o.Target {
								return true
							}
						}
						return false
					}
					return true
				}
			}
		}
	}
	return false
}

type scanContact = struct{ ID int }
type scanShot struct {
	Sprite int
	Trail  []json.RawMessage
}
type scan struct {
	Airborne  bool
	Abilities []ability
	X, Z      int
	Cells     string
	Contacts  []scanContact
	Pictures  []picture
	Shots     []scanShot
	Sounds    []struct {
		Clip, X, Z int
		MuffledPan *int
	}
}
type picture struct {
	Equipment       bool
	ID, X, Z, Width int
	Pawn            *int
	ProjectileSpan  float64
	Icon            bool
}
type order struct {
	Ability string `json:"ability,omitempty"`
	Number  int    `json:"number"`
	Action  string `json:"action"`
	X       int    `json:"x"`
	Z       int    `json:"z"`
	Target  int    `json:"target"`
}
type lease struct {
	Pawn   int    `json:"pawn"`
	Viewer string `json:"viewer"`
	Order  *order `json:"order"`
	Sound  bool   `json:"sound"`
}

// This limits active seats in one raid, not the number of viewers in the lobby.
const maxViewerRaiders = 30

type settings struct {
	Share       int  `json:"share"`
	Limit       int  `json:"limit"`
	AllowOne    bool `json:"allowOne"`
	Seconds     int  `json:"seconds"`
	IdleSeconds int  `json:"idleSeconds"`
}

func (v settings) clamp() settings {
	v.Share = max(0, min(100, v.Share))
	v.Limit = max(1, min(maxViewerRaiders, v.Limit))
	v.Seconds = max(5, min(60, v.Seconds))
	v.IdleSeconds = max(30, min(600, v.IdleSeconds))
	return v
}

type input struct {
	compactEffects bool // set by the negotiated socket only
	LoadedPawn     int
	order
	settings
	Key, Name, Raid, Participant string
	KnownSample                  int64
	KnownPawn                    int
	PingMs                       *int
	Sound                        bool
	ID                           int
	Cells, Known                 []int
}
type debrief struct {
	Pawn       string `json:"pawn"`
	LastStatus string `json:"lastStatus"`
	Orders     int    `json:"orders"`
	Assault    bool   `json:"assault"`
	Raid       string `json:"raid"`
	ID         int    `json:"id"`
	Outcome    string `json:"outcome"`
	Ending     string `json:"ending"`
}

func (o order) validOrder() bool {
	return o.Number > 0 && o.Number <= 2147483647 && o.X >= 0 && o.X <= 32767 && o.Z >= 0 && o.Z <= 32767 && o.Target >= -2147483648 && o.Target <= 2147483647
}
func allowed(action, mission string) bool {
	switch action {
	case "steal":
		return mission == "Looting"
	case "kidnap":
		return mission == "Kidnapping"
	case "cast", "rescue", "attack", "melee", "fire", "ignite", "shootObject", "meleeObject", "move", "hold", "withdraw":
		return true
	}
	return false
}
