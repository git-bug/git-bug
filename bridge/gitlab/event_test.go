package gitlab

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gitlab.com/gitlab-org/api/client-go"
)

var _ Event = mockEvent(0)

type mockEvent int64

func (m mockEvent) ID() string           { panic("implement me") }
func (m mockEvent) UserID() int64        { panic("implement me") }
func (m mockEvent) Kind() EventKind      { panic("implement me") }
func (m mockEvent) CreatedAt() time.Time { return time.Unix(int64(m), 0) }

func TestSortedEvents(t *testing.T) {
	makeInput := func(times ...int64) chan Event {
		out := make(chan Event)
		go func() {
			for _, t := range times {
				out <- mockEvent(t)
			}
			close(out)
		}()
		return out
	}

	sorted := SortedEvents(
		makeInput(),
		makeInput(1, 7, 9, 19),
		makeInput(2, 8, 23),
		makeInput(35, 48, 59, 64, 721),
	)

	var previous Event
	for event := range sorted {
		if previous != nil {
			require.True(t, previous.CreatedAt().Before(event.CreatedAt()))
		}
		previous = event
	}
}

func TestNoteEventKind(t *testing.T) {
	tests := []struct {
		name   string
		system bool
		body   string
		want   EventKind
	}{
		{
			name: "comment",
			body: `I'd rather rename this to **Crash on startup**`,
			want: EventComment,
		},
		{
			name:   "title change",
			system: true,
			body:   `changed title from **some title** to **some{+ new +}title**`,
			want:   EventTitleChanged,
		},
		{
			name:   "issue type change",
			system: true,
			body:   `changed type to **Incident**`,
			want:   EventChangedType,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			n := NoteEvent{gitlab.Note{System: tt.system, Body: tt.body}}
			require.Equal(t, tt.want, n.Kind())
		})
	}
}
