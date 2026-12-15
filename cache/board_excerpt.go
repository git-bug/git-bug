package cache

import (
	"time"

	"github.com/git-bug/git-bug/entities/board"
	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/util/lamport"
)

var _ Excerpt = &BoardExcerpt{}

// BoardExcerpt holds a subset of the board values to be able to list boards, and
// find those holding an entity, efficiently, without having to read and compile
// each raw board.
type BoardExcerpt struct {
	id entity.Id

	CreateLamportTime lamport.Time
	EditLamportTime   lamport.Time
	CreateUnixTime    int64
	EditUnixTime      int64

	Title       string
	Description string
	Actors      []entity.Id
	// Entities are the entities that the items of the board refer to: a draft
	// refers to none.
	Entities []board.Reference
}

// newBoardExcerpt builds the excerpt of the board in state snap, whose committed
// state has the lamport times createTime and editTime.
func newBoardExcerpt(snap *board.Snapshot, createTime, editTime lamport.Time) *BoardExcerpt {
	actorsIds := make([]entity.Id, 0, len(snap.Actors))
	for _, actor := range snap.Actors {
		actorsIds = append(actorsIds, actor.Id())
	}

	var entities []board.Reference
	for _, item := range snap.Items {
		if !item.IsDraft() {
			entities = append(entities, item.Entity)
		}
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
		Entities:          entities,
	}
}

func (b *BoardExcerpt) setId(id entity.Id) {
	b.id = id
}

func (b *BoardExcerpt) Id() entity.Id {
	return b.id
}

// itemRelation is the relation of the links of a board to the entities its
// items refer to, see itemLink.
const itemRelation = "item"

// itemLink returns the link of a board to the entity ref, which one of its items
// refers to.
func itemLink(ref board.Reference) link {
	return link{relation: itemRelation, namespace: ref.Namespace, target: ref.Id}
}

// links returns the links of the board to the entities its items refer to.
func (b *BoardExcerpt) links() []link {
	links := make([]link, len(b.Entities))
	for i, ref := range b.Entities {
		links[i] = itemLink(ref)
	}
	return sortLinks(links)
}

func (b *BoardExcerpt) CreateTime() time.Time {
	return time.Unix(b.CreateUnixTime, 0)
}

func (b *BoardExcerpt) EditTime() time.Time {
	return time.Unix(b.EditUnixTime, 0)
}
