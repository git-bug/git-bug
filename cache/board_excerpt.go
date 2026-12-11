package cache

import (
	"time"

	"github.com/git-bug/git-bug/entities/board"
	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/util/lamport"
)

var _ Excerpt = &BoardExcerpt{}

// BoardExcerpt holds a subset of the board values to be able to list boards
// efficiently, without having to read and compile each raw board.
type BoardExcerpt struct {
	id entity.Id

	CreateLamportTime lamport.Time
	EditLamportTime   lamport.Time
	CreateUnixTime    int64
	EditUnixTime      int64

	Title       string
	Description string
	Actors      []entity.Id
}

// newBoardExcerpt builds the excerpt of the board in state snap, whose committed
// state has the lamport times createTime and editTime.
func newBoardExcerpt(snap *board.Snapshot, createTime, editTime lamport.Time) *BoardExcerpt {
	actorsIds := make([]entity.Id, 0, len(snap.Actors))
	for _, actor := range snap.Actors {
		actorsIds = append(actorsIds, actor.Id())
	}

	return &BoardExcerpt{
		id:                snap.Id(),
		CreateLamportTime: createTime,
		EditLamportTime:   editTime,
		CreateUnixTime:    snap.CreateTime.Unix(),
		EditUnixTime:      snap.EditTime().Unix(),
		Title:             snap.Title,
		Description:       snap.Description,
		Actors:            actorsIds,
	}
}

func (b *BoardExcerpt) setId(id entity.Id) {
	b.id = id
}

func (b *BoardExcerpt) Id() entity.Id {
	return b.id
}

func (b *BoardExcerpt) CreateTime() time.Time {
	return time.Unix(b.CreateUnixTime, 0)
}

func (b *BoardExcerpt) EditTime() time.Time {
	return time.Unix(b.EditUnixTime, 0)
}
