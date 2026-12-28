package bugview

import (
	"context"

	"github.com/git-bug/git-bug/entities/board"
	"github.com/git-bug/git-bug/entities/bug"
	"github.com/git-bug/git-bug/entities/common"
	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/termui2/component"
	"github.com/git-bug/git-bug/termui2/ui"
)

// data is what the screen shows of the bug, read at once.
type data struct {
	snap   *bug.Snapshot
	title  string
	author string
	// comments are the comments of the timeline, the first one opening the bug
	comments []*bug.CommentTimelineItem
	// names are the names of the identities the timeline and the sidebar
	// refer to by id
	names map[entity.Id]string
	// related are the bugs the timeline and the sidebar refer to
	related      map[entity.Id]relative
	dependents   []entity.Id
	boards       []place
	participants []entity.Id
	ready        bool
}

// relative is another bug, as the screen shows it.
type relative struct {
	id     entity.Id
	known  bool
	title  string
	status common.Status
}

// place is a board holding the bug.
type place struct {
	id     entity.Id
	title  string
	column string
}

// load reads the bug and what the screen shows around it.
func load(ctx context.Context, env *ui.Env, id entity.Id) (*data, error) {
	snap, err := env.Repo.Bugs().ResolveSnapshot(ctx, id)
	if err != nil {
		return nil, err
	}
	d := &data{
		snap:    snap,
		title:   component.Sanitize(snap.Title),
		author:  shortName(snap.Author),
		names:   map[entity.Id]string{},
		related: map[entity.Id]relative{},
	}

	identities := append([]entity.Id{}, snap.Assignees...)
	bugs := append([]entity.Id{}, snap.Dependencies...)
	for _, item := range snap.Timeline {
		switch item := item.(type) {
		case *bug.CreateTimelineItem:
			d.comments = append(d.comments, &item.CommentTimelineItem)
		case *bug.AddCommentTimelineItem:
			d.comments = append(d.comments, &item.CommentTimelineItem)
		case *bug.AssigneeChangeTimelineItem:
			identities = append(identities, item.Added...)
			identities = append(identities, item.Removed...)
		case *bug.DependencyChangeTimelineItem:
			bugs = append(bugs, item.Added...)
			bugs = append(bugs, item.Removed...)
		}
	}

	for _, identityId := range identities {
		if _, ok := d.names[identityId]; ok {
			continue
		}
		name := identityId.Human() + " (unknown)"
		if excerpt, err := env.Repo.Identities().ResolveExcerpt(ctx, identityId); err == nil {
			name = excerpt.Name
			if name == "" {
				name = excerpt.Login
			}
		}
		d.names[identityId] = component.Sanitize(name)
	}

	d.dependents = env.Repo.Bugs().Dependents(ctx, id)
	for _, other := range append(bugs, d.dependents...) {
		if _, ok := d.related[other]; ok {
			continue
		}
		r := relative{id: other}
		if excerpt, err := env.Repo.Bugs().ResolveExcerpt(ctx, other); err == nil {
			r.known = true
			r.title = component.Sanitize(component.OneLine(excerpt.Title))
			r.status = excerpt.Status
		}
		d.related[other] = r
	}

	ref := board.Reference{Namespace: bug.Namespace, Id: id}
	for _, boardId := range env.Repo.Boards().AllIds() {
		b, err := env.Repo.Boards().ResolveSnapshot(ctx, boardId)
		if err != nil {
			return nil, err
		}
		if column, ok := columnOf(b, ref); ok {
			d.boards = append(d.boards, place{
				id:     boardId,
				title:  component.Sanitize(b.Title),
				column: component.Sanitize(column),
			})
		}
	}

	for _, participant := range snap.Participants {
		d.participants = append(d.participants, participant.Id())
		d.names[participant.Id()] = shortName(participant)
	}

	if snap.Status == common.OpenStatus && len(snap.Dependencies) > 0 {
		d.ready, err = env.Repo.Bugs().Ready(ctx, id)
		if err != nil {
			return nil, err
		}
	}

	return d, nil
}
