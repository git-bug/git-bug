// The actions changing the bug: most open an overlay, whose result comes back to
// the screen as a message, which apply stages.

package bugview

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/git-bug/git-bug/cache"
	"github.com/git-bug/git-bug/entities/board"
	"github.com/git-bug/git-bug/entities/bug"
	"github.com/git-bug/git-bug/entities/common"
	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/termui2/component"
	"github.com/git-bug/git-bug/termui2/ui"
	"github.com/git-bug/git-bug/util/text"
)

// the results of the overlays, delivered to the screen
type (
	titleMsg struct {
		bug   entity.Id
		title string
	}
	labelsMsg struct {
		bug    entity.Id
		labels []string
	}
	assigneesMsg struct {
		bug       entity.Id
		assignees []string
	}
	dependenciesMsg struct {
		bug          entity.Id
		dependencies []string
	}
	boardMsg struct {
		bug   entity.Id
		board entity.Id
	}
	columnMsg struct {
		bug    entity.Id
		board  entity.Id
		column entity.Id
	}
)

// apply stages the result of an action, and tells whether msg is one.
func apply(ctx context.Context, env *ui.Env, staged *ui.Staged, msg tea.Msg) (cmd tea.Cmd, ok bool) {
	var err error
	switch msg := msg.(type) {
	case titleMsg:
		err = setTitle(ctx, env, staged, msg)
	case labelsMsg:
		err = setLabels(ctx, env, staged, msg)
	case assigneesMsg:
		err = setAssignees(ctx, env, staged, msg)
	case dependenciesMsg:
		err = setDependencies(ctx, env, staged, msg)
	case boardMsg:
		cmd, err = pickColumn(ctx, env, msg)
	case columnMsg:
		err = placeOnBoard(ctx, env, staged, msg)
	default:
		return nil, false
	}
	if err != nil {
		return ui.Error(err), true
	}
	return cmd, true
}

// resolve returns the bug to change, recording it as changed by the screen.
func resolve(ctx context.Context, env *ui.Env, staged *ui.Staged, id entity.Id) (*cache.BugCache, error) {
	b, err := env.Repo.Bugs().Resolve(ctx, id)
	if err != nil {
		return nil, err
	}
	staged.Add(b)
	return b, nil
}

func toggleStatus(ctx context.Context, env *ui.Env, staged *ui.Staged, id entity.Id) error {
	b, err := resolve(ctx, env, staged, id)
	if err != nil {
		return err
	}
	if b.Snapshot().Status == common.OpenStatus {
		_, err = b.Close(ctx)
	} else {
		_, err = b.Open(ctx)
	}
	return err
}

func pickTitle(ctx context.Context, env *ui.Env, id entity.Id) (tea.Cmd, error) {
	snap, err := env.Repo.Bugs().ResolveSnapshot(ctx, id)
	if err != nil {
		return nil, err
	}
	prompt := component.NewPrompt(env.Theme, "Title", snap.Title, func(title string) tea.Msg {
		return titleMsg{bug: id, title: title}
	}).WithValidate(func(title string) error {
		if text.CleanupOneLine(title) == "" {
			return errors.New("the title can't be empty")
		}
		return nil
	})
	return ui.Cmd(ui.OverlayMsg{Overlay: prompt}), nil
}

func setTitle(ctx context.Context, env *ui.Env, staged *ui.Staged, msg titleMsg) error {
	title := text.CleanupOneLine(msg.title)
	b, err := resolve(ctx, env, staged, msg.bug)
	if err != nil {
		return err
	}
	if title == b.Snapshot().Title {
		return nil
	}
	_, err = b.SetTitle(ctx, title)
	return err
}

func pickLabels(ctx context.Context, env *ui.Env, id entity.Id) (tea.Cmd, error) {
	snap, err := env.Repo.Bugs().ResolveSnapshot(ctx, id)
	if err != nil {
		return nil, err
	}
	// a bug may hold labels that are no longer valid: they show, to be removed
	labels := env.Repo.Bugs().ValidLabels()
	for _, l := range snap.Labels {
		if !slices.Contains(labels, l) {
			labels = append(labels, l)
		}
	}
	slices.Sort(labels)

	items := make([]component.PickItem, len(labels))
	for i, l := range labels {
		items[i] = component.PickItem{
			Key:      l.String(),
			Text:     l.String(),
			Render:   env.Label(l, lipgloss.NewStyle()),
			Selected: slices.Contains(snap.Labels, l),
		}
	}
	picker := component.NewMultiPicker(env.Theme, "Labels", items, func(keys []string) tea.Msg {
		return labelsMsg{bug: id, labels: keys}
	})
	// when the config restricts the labels, only those it allows are offered
	if len(env.Repo.ProjectConfig().Snapshot().Labels.AllowedNames()) == 0 {
		picker.AllowNew()
	}
	return ui.Cmd(ui.OverlayMsg{Overlay: picker}), nil
}

func setLabels(ctx context.Context, env *ui.Env, staged *ui.Staged, msg labelsMsg) error {
	b, err := resolve(ctx, env, staged, msg.bug)
	if err != nil {
		return err
	}
	var current []string
	for _, l := range b.Snapshot().Labels {
		current = append(current, l.String())
	}
	added, removed := diff(current, msg.labels)
	if len(added) == 0 && len(removed) == 0 {
		return nil
	}
	_, _, err = b.ChangeLabels(ctx, added, removed)
	return err
}

func pickAssignees(ctx context.Context, env *ui.Env, id entity.Id) (tea.Cmd, error) {
	snap, err := env.Repo.Bugs().ResolveSnapshot(ctx, id)
	if err != nil {
		return nil, err
	}
	var items []component.PickItem
	for _, identityId := range env.Repo.Identities().AllIds() {
		excerpt, err := env.Repo.Identities().ResolveExcerpt(ctx, identityId)
		if err != nil {
			return nil, err
		}
		items = append(items, component.PickItem{
			Key:      identityId.String(),
			Text:     excerpt.DisplayName() + " " + identityId.Human(),
			Render:   env.Theme.Person.Render(excerpt.DisplayName()) + " " + env.Theme.Id.Render(identityId.Human()),
			Selected: slices.Contains(snap.Assignees, identityId),
		})
	}
	// an assignee may be absent from the repository: it shows, to be removed
	for _, assignee := range snap.Assignees {
		if !slices.ContainsFunc(items, func(item component.PickItem) bool { return item.Key == assignee.String() }) {
			items = append(items, component.PickItem{
				Key:      assignee.String(),
				Text:     assignee.Human(),
				Render:   env.Theme.Id.Render(assignee.Human()) + env.Theme.Dim.Render(" (unknown)"),
				Selected: true,
			})
		}
	}
	slices.SortFunc(items, func(a, b component.PickItem) int { return cmp.Compare(a.Text, b.Text) })

	// the user first, under the cursor: enter assigns them, or unassigns them.
	// Without a user set, there is no one to put first.
	if user, err := env.Repo.GetUserIdentity(ctx); err == nil {
		mine := func(item component.PickItem) bool { return item.Key == user.Id().String() }
		if i := slices.IndexFunc(items, mine); i >= 0 {
			me := items[i]
			me.Render += env.Theme.Dim.Render(" (me)")
			items = slices.Insert(slices.Delete(items, i, i+1), 0, me)
		}
	}

	picker := component.NewMultiPicker(env.Theme, "Assignees", items, func(keys []string) tea.Msg {
		return assigneesMsg{bug: id, assignees: keys}
	})
	return ui.Cmd(ui.OverlayMsg{Overlay: picker}), nil
}

func setAssignees(ctx context.Context, env *ui.Env, staged *ui.Staged, msg assigneesMsg) error {
	b, err := resolve(ctx, env, staged, msg.bug)
	if err != nil {
		return err
	}
	added, removed := diff(ids(b.Snapshot().Assignees), msg.assignees)
	if len(added) == 0 && len(removed) == 0 {
		return nil
	}
	_, _, err = b.ChangeAssignees(ctx, toIds(added), toIds(removed))
	return err
}

func pickDependencies(ctx context.Context, env *ui.Env, id entity.Id) (tea.Cmd, error) {
	snap, err := env.Repo.Bugs().ResolveSnapshot(ctx, id)
	if err != nil {
		return nil, err
	}
	var excerpts []*cache.BugExcerpt
	for _, other := range env.Repo.Bugs().AllIds() {
		if other == id {
			continue
		}
		excerpt, err := env.Repo.Bugs().ResolveExcerpt(ctx, other)
		if err != nil {
			return nil, err
		}
		excerpts = append(excerpts, excerpt)
	}
	// the most recently changed first: the likeliest to be picked
	slices.SortFunc(excerpts, func(a, b *cache.BugExcerpt) int {
		return cmp.Or(cmp.Compare(b.EditUnixTime, a.EditUnixTime), cmp.Compare(a.Id(), b.Id()))
	})

	items := make([]component.PickItem, 0, len(excerpts))
	for _, excerpt := range excerpts {
		items = append(items, component.PickItem{
			Key:      excerpt.Id().String(),
			Text:     excerpt.Id().Human() + " " + excerpt.Title,
			Render:   env.Theme.StatusIcon(excerpt.Status, lipgloss.NewStyle()) + " " + env.Theme.Id.Render(excerpt.Id().Human()) + " " + excerpt.Title,
			Selected: slices.Contains(snap.Dependencies, excerpt.Id()),
		})
	}
	// a dependency may be absent from the repository: it shows, to be removed
	for _, dependency := range snap.Dependencies {
		if !slices.ContainsFunc(items, func(item component.PickItem) bool { return item.Key == dependency.String() }) {
			items = append(items, component.PickItem{
				Key:      dependency.String(),
				Text:     dependency.Human(),
				Render:   env.Theme.Id.Render(dependency.Human()) + env.Theme.Dim.Render(" (unknown)"),
				Selected: true,
			})
		}
	}

	picker := component.NewMultiPicker(env.Theme, "Dependencies: the bugs to finish first", items, func(keys []string) tea.Msg {
		return dependenciesMsg{bug: id, dependencies: keys}
	})
	return ui.Cmd(ui.OverlayMsg{Overlay: picker}), nil
}

func setDependencies(ctx context.Context, env *ui.Env, staged *ui.Staged, msg dependenciesMsg) error {
	b, err := resolve(ctx, env, staged, msg.bug)
	if err != nil {
		return err
	}
	added, removed := diff(ids(b.Snapshot().Dependencies), msg.dependencies)
	for _, dependency := range added {
		if _, err := b.AddDependency(ctx, entity.Id(dependency)); err != nil {
			return err
		}
	}
	for _, dependency := range removed {
		if _, err := b.RemoveDependency(ctx, entity.Id(dependency)); err != nil {
			return err
		}
	}
	return nil
}

func pickBoard(ctx context.Context, env *ui.Env, id entity.Id) (tea.Cmd, error) {
	ref := board.Reference{Namespace: bug.Namespace, Id: id}

	var items []component.PickItem
	for _, boardId := range env.Repo.Boards().AllIds() {
		snap, err := env.Repo.Boards().ResolveSnapshot(ctx, boardId)
		if err != nil {
			return nil, err
		}
		render := snap.Title
		if column, ok := columnOf(snap, ref); ok {
			render += env.Theme.Dim.Render(" · in " + column)
		}
		items = append(items, component.PickItem{Key: boardId.String(), Text: snap.Title, Render: render})
	}
	if len(items) == 0 {
		return nil, errors.New("there is no board")
	}
	slices.SortFunc(items, func(a, b component.PickItem) int { return cmp.Compare(a.Text, b.Text) })

	picker := component.NewPicker(env.Theme, "Add to the board", items, func(key string) tea.Msg {
		return boardMsg{bug: id, board: entity.Id(key)}
	})
	return ui.Cmd(ui.OverlayMsg{Overlay: picker}), nil
}

func pickColumn(ctx context.Context, env *ui.Env, msg boardMsg) (tea.Cmd, error) {
	snap, err := env.Repo.Boards().ResolveSnapshot(ctx, msg.board)
	if err != nil {
		return nil, err
	}
	items := []component.PickItem{{Key: "", Text: "No column", Render: env.Theme.Dim.Render("No column")}}
	for _, column := range snap.Columns {
		items = append(items, component.PickItem{Key: column.Id.String(), Text: column.Name})
	}
	picker := component.NewPicker(env.Theme, fmt.Sprintf("Column of %s", snap.Title), items, func(key string) tea.Msg {
		return columnMsg{bug: msg.bug, board: msg.board, column: entity.Id(key)}
	})
	return ui.Cmd(ui.OverlayMsg{Overlay: picker}), nil
}

// placeOnBoard adds the bug at the end of the column, or moves it there if the
// board holds it already.
func placeOnBoard(ctx context.Context, env *ui.Env, staged *ui.Staged, msg columnMsg) error {
	b, err := env.Repo.Boards().Resolve(ctx, msg.board)
	if err != nil {
		return err
	}
	staged.Add(b)

	ref := board.Reference{Namespace: bug.Namespace, Id: msg.bug}
	for _, item := range b.Snapshot().Items {
		if item.Entity == ref {
			_, err = b.MoveItems(ctx, []entity.Id{item.Id}, msg.column, "", "")
			return err
		}
	}
	_, _, err = b.AddItemEntity(ctx, ref, msg.column, "", "")
	return err
}

// columnOf returns the name of the column holding the entity on the board, and
// whether the board holds it.
func columnOf(snap *board.Snapshot, ref board.Reference) (string, bool) {
	for _, item := range snap.Items {
		if item.Entity != ref {
			continue
		}
		if item.Column == "" {
			return "no column", true
		}
		for _, column := range snap.Columns {
			if column.Id == item.Column {
				return column.Name, true
			}
		}
		return "no column", true
	}
	return "", false
}

// diff returns what is in wanted and not in current, and the reverse.
func diff(current, wanted []string) (added, removed []string) {
	for _, w := range wanted {
		if !slices.Contains(current, w) {
			added = append(added, w)
		}
	}
	for _, c := range current {
		if !slices.Contains(wanted, c) {
			removed = append(removed, c)
		}
	}
	return added, removed
}

func ids(in []entity.Id) []string {
	res := make([]string, len(in))
	for i, id := range in {
		res[i] = id.String()
	}
	return res
}

func toIds(in []string) []entity.Id {
	res := make([]entity.Id, len(in))
	for i, s := range in {
		res[i] = entity.Id(s)
	}
	return res
}
