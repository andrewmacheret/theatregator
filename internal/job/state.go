package job

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"slices"

	"github.com/andrewmacheret/theatregator/internal/shows"
	"github.com/andrewmacheret/theatregator/internal/store"
)

const stateFile = "state.json.gz"

// State is what one run leaves for the next. Groups' names and pages come from the seed instead.
type State struct {
	Updated  string                 `json:"updated"`
	Groups   map[string]*GroupState `json:"groups"`
	Posters  map[string]*Poster     `json:"posters"`  // by picture address
	Problems map[string]string      `json:"problems"` // the ones already emailed, and the day they started
	Summary  string                 `json:"summary"`  // the day of the last summary email
	Named    map[string]string      `json:"named"`    // possible new groups already in a summary, and its day
	AIReads  map[string]int         `json:"ai_reads"` // changes each AI model read since that summary
}

type GroupState struct {
	Shows    []*shows.Show         `json:"shows"`
	Pages    map[string]*PageState `json:"pages"`
	Since    string                `json:"since,omitempty"`     // the day of the oldest change nobody has read
	Failures int                   `json:"failures,omitempty"`  // times the AI failed to read that change
	LastRead string                `json:"last_read,omitempty"` // the last day the AI read the group
	Found    map[string]string     `json:"found,omitempty"`     // pages we found that list its shows, and the day
	Seeded   []string              `json:"seeded,omitempty"`    // the seed's shows it has been given
	LastShow string                `json:"last_show,omitempty"` // the last day it had a show to list
	Quiet    string                `json:"quiet,omitempty"`     // the day a summary said it has had none for a while
}

// PageState is a page as we last understood it.
type PageState struct {
	Keys     []uint32 `json:"keys,omitempty"` // hashes of its lines
	Read     string   `json:"read,omitempty"` // the last day it loaded
	New      bool     `json:"new,omitempty"`  // we found it, so everything on it is news until it's read
	Bad      string   `json:"bad,omitempty"`  // the first day it didn't
	Why      string   `json:"why,omitempty"`
	Short    int      `json:"short,omitempty"`     // runs in a row it was much shorter than usual
	Rows     []string `json:"rows,omitempty"`      // the performances the ticket reader found on it
	RowsLost int      `json:"rows_lost,omitempty"` // runs in a row most of those were missing
}

type Poster struct {
	Name string `json:"name,omitempty"`
	Bad  string `json:"bad,omitempty"` // the day it last failed
}

// loadState returns the last run's state, with any groups and shows added to the seed since, and its
// corrections to shows' types.
func loadState(s store.Store, seed *shows.Seed) (*State, error) {
	st := &State{}
	b, err := s.Get(stateFile)
	if err != nil {
		return nil, err
	}
	if b != nil {
		z, err := gzip.NewReader(bytes.NewReader(b))
		if err != nil {
			return nil, err
		}
		if b, err = io.ReadAll(z); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(b, st); err != nil {
			return nil, err
		}
	}
	if st.Groups == nil {
		st.Groups = map[string]*GroupState{}
	}
	if st.Posters == nil {
		st.Posters = map[string]*Poster{}
	}
	if st.Problems == nil {
		st.Problems = map[string]string{}
	}
	if st.Named == nil {
		st.Named = map[string]string{}
	}
	if st.AIReads == nil {
		st.AIReads = map[string]int{}
	}
	for _, g := range seed.Groups {
		gs := st.Groups[g.ID]
		if gs == nil {
			gs = &GroupState{}
			st.Groups[g.ID] = gs
		}
		for _, s := range g.Shows {
			if slices.Contains(gs.Seeded, s.ID) {
				continue
			}
			gs.Seeded = append(gs.Seeded, s.ID)
			if i := slices.IndexFunc(gs.Shows, func(o *shows.Show) bool { return o.ID == s.ID }); i < 0 {
				gs.Shows = append(gs.Shows, s)
			} else if gs.Shows[i].End == "" {
				gs.Shows[i].End = s.End
			}
		}
		for _, s := range gs.Shows {
			types := s.Types
			if t := seed.Types[s.ID]; t != nil {
				types = t
			}
			s.SetTypes(types)
		}
		if gs.Pages == nil {
			gs.Pages = map[string]*PageState{}
		}
	}
	return st, nil
}

func saveState(s store.Store, st *State) error {
	var b bytes.Buffer
	z := gzip.NewWriter(&b)
	if err := json.NewEncoder(z).Encode(st); err != nil {
		return err
	}
	if err := z.Close(); err != nil {
		return err
	}
	return s.Put(stateFile, b.Bytes(), "application/gzip", "")
}
