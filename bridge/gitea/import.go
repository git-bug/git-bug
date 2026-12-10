package gitea

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	gitea "gitea.dev/sdk"

	"github.com/git-bug/git-bug/bridge/core"
	"github.com/git-bug/git-bug/bridge/gitea/iterator"
	"github.com/git-bug/git-bug/cache"
	bugpkg "github.com/git-bug/git-bug/entities/bug"
	"github.com/git-bug/git-bug/entities/common"
	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/entity/dag"
	"github.com/git-bug/git-bug/repository"
	"github.com/git-bug/git-bug/util/text"
)

// implements the Importer interface
type giteaImporter struct {
	conf core.Configuration

	// default client
	client *gitea.Client

	// iterator
	iterator *iterator.Iterator

	// send only channel
	out chan<- core.ImportResult
	// Per-issue operation results wait for successful persistence.
	pending *[]core.ImportResult
}

const DeletedIdentity = "@deleted-user"

func (gi *giteaImporter) Init(ctx context.Context, repo *cache.RepoCache, conf core.Configuration) error {
	gi.conf = conf

	token, err := configuredToken(repo, conf)
	if err != nil {
		return err
	}

	gi.client, err = buildClient(conf[confKeyBaseURL], token)
	if err != nil {
		return err
	}

	return checkIssueTracker(ctx, gi.client, conf[confKeyOwner], conf[confKeyProject])
}

// ImportAll iterate over all the configured repository issues (comments) and ensure the creation
// of the missing issues / comments / label events / title changes ...
func (gi *giteaImporter) ImportAll(ctx context.Context, repo *cache.RepoCache, since time.Time) (<-chan core.ImportResult, error) {
	gi.iterator = iterator.NewIterator(ctx, gi.client, 10, gi.conf[confKeyOwner], gi.conf[confKeyProject], defaultTimeout, since)
	out := make(chan core.ImportResult)
	gi.out = out

	go func() {
		defer close(gi.out)

		// Loop over all matching issues
		for gi.iterator.NextIssue() {
			var pending []core.ImportResult
			gi.pending = &pending
			issue := gi.iterator.IssueValue()

			// Buffer a new issue's history before creation so its first title
			// comes from the oldest rename, not the current issue listing.
			existing, lookupErr := repo.Bugs().ResolveMatcher(ctx, func(excerpt *cache.BugExcerpt) bool {
				return excerpt.CreateMetadata[core.MetaKeyOrigin] == target &&
					excerpt.CreateMetadata[metaKeyGiteaID] == strconv.FormatInt(issue.Index, 10) &&
					excerpt.CreateMetadata[metaKeyGiteaBaseURL] == gi.conf[confKeyBaseURL] &&
					excerpt.CreateMetadata[metaKeyGiteaOwner] == gi.conf[confKeyOwner] &&
					excerpt.CreateMetadata[metaKeyGiteaProject] == gi.conf[confKeyProject]
			})
			if lookupErr != nil && !entity.IsErrNotFound(lookupErr) {
				gi.reportError(ctx, lookupErr, "issue lookup")
				return
			}
			newIssue := entity.IsErrNotFound(lookupErr)
			historyComplete := false
			if existing != nil {
				_, historyComplete = existing.Snapshot().GetCreateMetadata(metaKeyGiteaHistoryComplete)
			}
			if !historyComplete {
				gi.iterator.SetTimelineSince(time.Time{})
			} else {
				gi.iterator.SetTimelineSince(since)
			}
			var events []iterator.TimelineEvent
			initialTitle := issue.Title
			seenRename := false
			for gi.iterator.NextEvent() {
				event := gi.iterator.EventValue()
				events = append(events, event)
				if newIssue {
					if rename, ok := event.(*iterator.RenameEvent); ok && !seenRename && rename.OldName != "" {
						initialTitle = rename.OldName
						seenRename = true
					}
				}
			}
			b, _, err := gi.ensureIssue(ctx, repo, issue, initialTitle)
			if err != nil {
				gi.reportError(ctx, err, "issue creation")
				return
			}
			if err = gi.iterator.Error(); err != nil {
				gi.reportBugError(ctx, err, "fetch timeline", b.Id())
				return
			}
			for _, event := range events {
				if err = gi.importEvent(ctx, repo, b, event); err != nil {
					gi.reportBugError(ctx, err, "import timeline event", b.Id())
					return
				}
			}

			if err = gi.reconcileLabels(ctx, repo, b, issue); err != nil {
				gi.reportBugError(ctx, err, "reconcile labels", b.Id())
				return
			}

			if err = gi.reconcileStatus(ctx, repo, b, issue); err != nil {
				gi.reportBugError(ctx, err, "reconcile status", b.Id())
				return
			}

			if !historyComplete {
				if _, err := b.SetMetadataRaw(b.Snapshot().Author, time.Now().Unix(), b.Snapshot().Operations[0].Id(), map[string]string{metaKeyGiteaHistoryComplete: "true"}); err != nil {
					gi.reportBugError(ctx, err, "mark complete history", b.Id())
					return
				}
			}
			if !b.NeedCommit() {
				gi.sendImportResult(ctx, core.NewImportNothing(b.Id(), "no imported operation"))
			} else if err := b.Commit(ctx); err != nil {
				// commit bug state
				gi.reportBugError(ctx, err, "bug commit", b.Id())
				return
			}
			gi.pending = nil
			for _, result := range pending {
				gi.sendImportResult(ctx, result)
			}
		}

		if err := gi.iterator.Error(); err != nil {
			gi.reportError(ctx, err, "fetching issues")
		}
	}()

	return out, nil
}

func (gi *giteaImporter) reportError(ctx context.Context, err error, when string) {
	gi.reportBugError(ctx, err, when, "")
}

// reportBugError reports an error that concerns an already-created bug.
func (gi *giteaImporter) reportBugError(ctx context.Context, err error, when string, id entity.Id) {
	gi.sendImportResult(ctx, core.NewImportError(fmt.Errorf("%s: %w", when, err), id))
}

func (gi *giteaImporter) sendImportResult(ctx context.Context, result core.ImportResult) {
	if gi.pending != nil && result.Event != core.ImportEventError && result.Event != core.ImportEventBug && result.Event != core.ImportEventIdentity {
		*gi.pending = append(*gi.pending, result)
		return
	}
	select {
	case gi.out <- result:
	// Handle cancellation.
	case <-ctx.Done():
	}
}

func (gi *giteaImporter) importEvent(ctx context.Context, repo *cache.RepoCache, bug *cache.BugCache, event iterator.TimelineEvent) error {
	switch e := event.(type) {
	case *iterator.LabelEvent:
		return gi.importLabel(ctx, repo, bug, e)
	case *iterator.CommentEvent:
		return gi.importComment(ctx, repo, bug, e)
	case *iterator.RenameEvent:
		return gi.importRename(ctx, repo, bug, e)
	case *iterator.StatusEvent:
		return gi.importStatus(ctx, repo, bug, e)
	}
	return fmt.Errorf("unsupported timeline event %T", event)
}

// timelineEventKey identifies a timeline event across imports. Gitea event IDs
// are unique, but the type and time are included so events without an ID
// (as some servers and test fixtures send) still get distinct keys.
func timelineEventKey(kind string, id int64, at time.Time) string {
	return fmt.Sprintf("%s:%d:%d", kind, id, at.Unix())
}

// alreadyImported reports whether an operation carrying the given timeline
// event key exists on the bug.
func alreadyImported(bug *cache.BugCache, key string) bool {
	if _, seen := bug.Snapshot().GetCreateMetadata("gitea-seen:" + key); seen {
		return true
	}
	for _, op := range bug.Snapshot().Operations {
		if v, ok := op.GetMetadata(metaKeyGiteaEvent); ok && v == key {
			return true
		}
	}
	return false
}

// rememberEvent records an observed no-op without adding a state change.
// Full pulls must not replay it after a later local edit.
func rememberEvent(b *cache.BugCache, key string) error {
	_, err := b.SetMetadataRaw(b.Snapshot().Author, time.Now().Unix(), b.Snapshot().Operations[0].Id(), map[string]string{"gitea-seen:" + key: "true"})
	return err
}

func (gi *giteaImporter) importComment(ctx context.Context, repo *cache.RepoCache, bug *cache.BugCache, remoteComment *iterator.CommentEvent) error {
	author, err := gi.ensurePerson(ctx, repo, remoteComment.Poster)
	if err != nil {
		return err
	}

	// Needed for deduplication.
	giteaId := strconv.FormatInt(remoteComment.ID, 10)
	metadata := map[string]string{metaKeyGiteaCommentID: giteaId}

	// Check if we've already imported this comment. Only comment creations
	// count: edits carry the same metadata but aren't comments themselves.
	// This isn't as slow as it looks, we're only iterating events on the current issue.
	var op dag.Operation
	for _, candidate := range bug.Snapshot().Operations {
		if _, isAdd := candidate.(*bugpkg.AddCommentOperation); !isAdd {
			continue
		}
		if existingId, ok := candidate.GetMetadata(metaKeyGiteaCommentID); ok && existingId == giteaId {
			op = candidate
			break
		}
	}

	// Check if we're creating a new comment or just updating an existing one.
	// Forgejo doesn't have an API for this unfortunately, so we're stuck with comparing
	// the body text. Note this means we might miss intermediate edits.
	body := text.Cleanup(remoteComment.Body)
	if op != nil {
		localComment, err := bug.Snapshot().SearchCommentByOpId(op.Id())
		if err != nil {
			return err
		}
		if localComment == nil {
			panic("found bug by metadata, but not by op ID?")
		}

		if localComment.Message == body || hasPendingCommentEdit(bug, op.Id()) {
			return nil
		}
		_, err = bug.EditCommentRaw(author, remoteComment.Updated.Unix(),
			localComment.CombinedId(), body, metadata)
		if err == nil {
			gi.sendImportResult(ctx, core.NewImportCommentEdition(bug.Id(), localComment.CombinedId()))
		}
		return err
	}

	id, _, err := bug.AddCommentRaw(author, remoteComment.Created.Unix(), body,
		make([]repository.Hash, 0), metadata)
	if err == nil {
		gi.sendImportResult(ctx, core.NewImportComment(bug.Id(), id))
	}
	return err
}

func hasPendingCommentEdit(b *cache.BugCache, target entity.Id) bool {
	for _, op := range b.Snapshot().Operations {
		if edit, ok := op.(*bugpkg.EditCommentOperation); ok && edit.Target == target && !isExportedOrImported(op) {
			return true
		}
	}
	return false
}

func (gi *giteaImporter) importLabel(ctx context.Context, repo *cache.RepoCache, bug *cache.BugCache, event *iterator.LabelEvent) error {
	// Gitea sends no label object when the label has since been deleted.
	// There is no name to apply; reconcileLabels handles the current state.
	if event.Label == nil {
		return nil
	}

	kind := "label-remove"
	if event.Kind == iterator.LabelAdded {
		kind = "label-add"
	}
	key := timelineEventKey(kind, int64(event.ID), event.UpdatedAt)
	if alreadyImported(bug, key) {
		return nil
	}

	// Compare names case-insensitively, so an upstream "Bug" does not end
	// up next to an existing local "bug".
	local, present := findLabelFold(bug, event.Label.Name)
	var added, removed []string
	switch {
	case event.Kind == iterator.LabelAdded && !present:
		added = []string{event.Label.Name}
	case event.Kind == iterator.LabelRemoved && present:
		removed = []string{local}
	default:
		return rememberEvent(bug, key)
	}

	author, err := gi.ensurePerson(ctx, repo, event.Poster)
	if err != nil {
		return err
	}

	op, err := bug.ForceChangeLabelsRaw(
		author,
		event.UpdatedAt.Unix(),
		added,
		removed,
		map[string]string{
			metaKeyGiteaID:    strconv.FormatInt(event.Label.ID, 10),
			metaKeyGiteaEvent: key,
		},
	)
	if err == nil {
		gi.sendImportResult(ctx, core.NewImportLabelChange(bug.Id(), op.Id()))
	}
	return err
}

// findLabelFold returns the bug's label equal to name ignoring case.
func findLabelFold(bug *cache.BugCache, name string) (string, bool) {
	for _, l := range bug.Snapshot().Labels {
		if strings.EqualFold(string(l), name) {
			return string(l), true
		}
	}
	return "", false
}

// reconcileLabels brings the bug's labels in line with the issue's current
// upstream labels. Timeline events report labels under their current name, so
// replaying them misses renames; this catches renames and any other drift.
//
// Only labels that a Gitea import added are removed, so labels added locally
// in git-bug survive. A nil label list means the server didn't report labels
// (Gitea always sends an array), so nothing is reconciled.
func (gi *giteaImporter) reconcileLabels(ctx context.Context, repo *cache.RepoCache, bug *cache.BugCache, issue *gitea.Issue) error {
	if issue.Labels == nil {
		return nil
	}

	imported := map[string]bool{}
	pending := map[string]bool{}
	for _, op := range bug.Snapshot().Operations {
		labelOp, ok := op.(*bugpkg.LabelChangeOperation)
		if !ok {
			continue
		}
		for _, name := range append(append([]common.Label{}, labelOp.Added...), labelOp.Removed...) {
			pending[strings.ToLower(string(name))] = !isExportedOrImported(op)
		}
		if !isExportedOrImported(op) {
			continue
		}
		for _, l := range labelOp.Added {
			imported[strings.ToLower(string(l))] = true
		}
		for _, l := range labelOp.Removed {
			delete(imported, strings.ToLower(string(l)))
		}
	}

	upstream := map[string]bool{}
	var added []string
	for _, l := range issue.Labels {
		if l == nil {
			continue
		}
		upstream[strings.ToLower(l.Name)] = true
		if _, present := findLabelFold(bug, l.Name); !present && !pending[strings.ToLower(l.Name)] {
			added = append(added, l.Name)
		}
	}
	var removed []string
	for _, l := range bug.Snapshot().Labels {
		folded := strings.ToLower(string(l))
		if !upstream[folded] && imported[folded] && !pending[folded] {
			removed = append(removed, string(l))
		}
	}
	if len(added) == 0 && len(removed) == 0 {
		return nil
	}

	// The timeline doesn't say who caused the drift (for example a label
	// rename), so attribute the change to the issue author.
	author, err := gi.ensurePerson(ctx, repo, issue.Poster)
	if err != nil {
		return err
	}
	at := issue.Updated
	if at.IsZero() {
		at = time.Now()
	}
	op, err := bug.ForceChangeLabelsRaw(author, at.Unix(), added, removed,
		map[string]string{metaKeyGiteaID: "reconcile"})
	if err == nil {
		gi.sendImportResult(ctx, core.NewImportLabelChange(bug.Id(), op.Id()))
	}
	return err
}

// reconcileStatus brings the bug's status in line with the issue's current
// upstream State. If an issue was closed or reopened without a corresponding
// timeline event (for example, closed by a commit or migrated from an
// external tracker), this reconciles the bug's status with upstream.
func (gi *giteaImporter) reconcileStatus(ctx context.Context, repo *cache.RepoCache, bug *cache.BugCache, issue *gitea.Issue) error {
	var targetStatus common.Status
	switch issue.State {
	case gitea.StateClosed:
		targetStatus = common.ClosedStatus
	case gitea.StateOpen:
		targetStatus = common.OpenStatus
	default:
		return nil
	}

	if bug.Snapshot().Status == targetStatus {
		return nil
	}
	ops := bug.Snapshot().Operations
	for i := len(ops) - 1; i >= 0; i-- {
		if _, ok := ops[i].(*bugpkg.SetStatusOperation); ok {
			if !isExportedOrImported(ops[i]) {
				return nil
			}
			break
		}
	}

	// The timeline doesn't say who changed the status, so attribute the
	// change to the issue author.
	author, err := gi.ensurePerson(ctx, repo, issue.Poster)
	if err != nil {
		return err
	}

	at := issue.Updated
	if targetStatus == common.ClosedStatus && issue.Closed != nil && !issue.Closed.IsZero() {
		at = *issue.Closed
	}
	if at.IsZero() {
		at = issue.Created
	}
	if at.IsZero() {
		at = time.Now()
	}

	metadata := map[string]string{metaKeyGiteaID: "reconcile"}
	var op dag.Operation
	if targetStatus == common.ClosedStatus {
		op, err = bug.CloseRaw(author, at.Unix(), metadata)
	} else {
		op, err = bug.OpenRaw(author, at.Unix(), metadata)
	}
	if err == nil {
		gi.sendImportResult(ctx, core.NewImportStatusChange(bug.Id(), op.Id()))
	}
	return err
}

func (gi *giteaImporter) importRename(ctx context.Context, repo *cache.RepoCache, bug *cache.BugCache, rename *iterator.RenameEvent) error {
	key := timelineEventKey("change_title", rename.ID, rename.Updated)
	if alreadyImported(bug, key) {
		return nil
	}

	author, err := gi.ensurePerson(ctx, repo, rename.Poster)
	if err != nil {
		return err
	}

	op, err := bug.SetTitleRaw(
		author,
		rename.Updated.Unix(),
		cleanTitle(rename.NewName),
		map[string]string{metaKeyGiteaEvent: key},
	)
	if err == nil {
		gi.sendImportResult(ctx, core.NewImportTitleEdition(bug.Id(), op.Id()))
	}
	return err
}

func (gi *giteaImporter) importStatus(ctx context.Context, repo *cache.RepoCache, bug *cache.BugCache, event *iterator.StatusEvent) error {
	kind := "reopen"
	if event.Closed {
		kind = "close"
	}
	key := timelineEventKey(kind, event.ID, event.Created)
	status := common.OpenStatus
	if event.Closed {
		status = common.ClosedStatus
	}
	// A status that is already current carries no new information, for
	// example the echo of a change that git-bug exported.
	if alreadyImported(bug, key) {
		return nil
	}
	if bug.Snapshot().Status == status {
		return rememberEvent(bug, key)
	}

	author, err := gi.ensurePerson(ctx, repo, event.Poster)
	if err != nil {
		return err
	}

	metadata := map[string]string{metaKeyGiteaEvent: key}
	var op dag.Operation
	if event.Closed {
		op, err = bug.CloseRaw(author, event.Created.Unix(), metadata)
	} else {
		op, err = bug.OpenRaw(author, event.Created.Unix(), metadata)
	}
	if err == nil {
		gi.sendImportResult(ctx, core.NewImportStatusChange(bug.Id(), op.Id()))
	}
	return err
}

// EmptyTitlePlaceholder replaces titles that are empty after cleanup, since
// git-bug rejects empty titles. Matches the GitHub bridge.
const EmptyTitlePlaceholder = "<empty string>"

func cleanTitle(title string) string {
	title = text.CleanupOneLine(title)
	if text.Empty(title) {
		return EmptyTitlePlaceholder
	}
	return title
}

func (gi *giteaImporter) ensureIssue(ctx context.Context, repo *cache.RepoCache, issue *gitea.Issue, initialTitle string) (*cache.BugCache, bool, error) {
	author, err := gi.ensurePerson(ctx, repo, issue.Poster)
	if err != nil {
		return nil, false, err
	}

	giteaID := strconv.FormatInt(issue.Index, 10)

	// resolve bug
	b, err := repo.Bugs().ResolveMatcher(ctx, func(excerpt *cache.BugExcerpt) bool {
		return excerpt.CreateMetadata[core.MetaKeyOrigin] == target &&
			excerpt.CreateMetadata[metaKeyGiteaID] == giteaID &&
			excerpt.CreateMetadata[metaKeyGiteaBaseURL] == gi.conf[confKeyBaseURL] &&
			excerpt.CreateMetadata[metaKeyGiteaOwner] == gi.conf[confKeyOwner] &&
			excerpt.CreateMetadata[metaKeyGiteaProject] == gi.conf[confKeyProject]
	})
	if err == nil {
		if err := gi.reconcileDescription(ctx, repo, b, issue); err != nil {
			return nil, false, err
		}
		return b, false, nil
	}
	if !entity.IsErrNotFound(err) {
		return nil, false, err
	}

	b, _, err = repo.Bugs().NewRaw(
		author,
		issue.Created.Unix(),
		cleanTitle(initialTitle),
		text.Cleanup(issue.Body),
		nil,
		map[string]string{
			core.MetaKeyOrigin:  target,
			metaKeyGiteaID:      giteaID,
			metaKeyGiteaOwner:   gi.conf[confKeyOwner],
			metaKeyGiteaProject: gi.conf[confKeyProject],
			metaKeyGiteaBaseURL: gi.conf[confKeyBaseURL],
		},
	)

	if err != nil {
		return nil, false, err
	}

	// Creation is staged like any other operation. Persist it before
	// reporting success or processing a timeline that may fail later.
	if err := b.Commit(ctx); err != nil {
		return nil, false, err
	}
	gi.sendImportResult(ctx, core.NewImportBug(b.Id()))

	return b, true, nil
}

func (gi *giteaImporter) reconcileDescription(ctx context.Context, repo *cache.RepoCache, b *cache.BugCache, issue *gitea.Issue) error {
	body := text.Cleanup(issue.Body)
	snap := b.Snapshot()
	if len(snap.Comments) == 0 || snap.Comments[0].Message == body {
		return nil
	}
	create := snap.Operations[0]
	if hasPendingCommentEdit(b, create.Id()) {
		return nil
	}
	author, err := gi.ensurePerson(ctx, repo, issue.Poster)
	if err != nil {
		return err
	}
	_, err = b.EditCommentRaw(author, issue.Updated.Unix(), snap.Comments[0].CombinedId(), body,
		map[string]string{metaKeyGiteaID: "reconcile"})
	if err == nil {
		gi.sendImportResult(ctx, core.NewImportCommentEdition(b.Id(), snap.Comments[0].CombinedId()))
	}
	return err
}

func (gi *giteaImporter) ensurePerson(ctx context.Context, repo *cache.RepoCache, poster *gitea.User) (*cache.IdentityCache, error) {
	if poster == nil {
		return gi.deletedIdentity(ctx, repo)
	}

	username := poster.UserName

	// Look first in the cache
	i, err := gi.getCachedIdentity(ctx, repo, username)
	if i != nil || err != nil {
		return i, err
	}

	ctx, cancel := context.WithTimeout(ctx, defaultTimeout)
	defer cancel()

	user, resp, err := gi.client.Users.GetUserInfo(ctx, username)
	if resp != nil && resp.StatusCode == 404 {
		user = &gitea.User{FullName: username, UserName: username}
	} else if err != nil {
		return nil, err
	}

	i, err = repo.Identities().NewRaw(ctx,
		user.FullName,
		user.Email,
		user.UserName,
		user.AvatarURL,
		nil,
		map[string]string{
			// because Gitea
			metaKeyGiteaLogin:       user.UserName,
			metaKeyGiteaScopedLogin: scopedLogin(gi.conf[confKeyBaseURL], user.UserName),
		},
	)
	if err != nil {
		return nil, err
	}

	gi.sendImportResult(ctx, core.NewImportIdentity(i.Id()))
	return i, nil
}

// Legacy identities carry only a username and cannot safely be assigned to
// an instance. Keep them intact; create scoped identities on the next import.
// scopedLogin identifies a remote account on one Gitea instance. Identity
// metadata must be text without control characters, so a space separates
// the parts: neither a normalized URL nor a Gitea login can contain one.
func scopedLogin(baseURL, login string) string {
	return baseURL + " " + login
}

func (gi *giteaImporter) getCachedIdentity(ctx context.Context, repo *cache.RepoCache, loginName string) (*cache.IdentityCache, error) {
	i, err := repo.Identities().ResolveIdentityImmutableMetadata(ctx, metaKeyGiteaScopedLogin, scopedLogin(gi.conf[confKeyBaseURL], loginName))
	if entity.IsErrNotFound(err) && loginName == gi.conf[confKeyDefaultLogin] {
		// Bridge configuration tags the local user with the unscoped login.
		// That login was verified against this instance's token.
		i, err = repo.Identities().ResolveIdentityImmutableMetadata(ctx, metaKeyGiteaLogin, loginName)
		if err == nil {
			if scoped, ok := i.ImmutableMetadata()[metaKeyGiteaScopedLogin]; ok && scoped != scopedLogin(gi.conf[confKeyBaseURL], loginName) {
				return nil, nil
			}
		}
		if entity.IsErrMultipleMatch(err) {
			// Ambiguous legacy identities; create a scoped one instead.
			return nil, nil
		}
	}
	if entity.IsErrNotFound(err) {
		return nil, nil
	}
	return i, err
}

func (gi *giteaImporter) deletedIdentity(ctx context.Context, repo *cache.RepoCache) (*cache.IdentityCache, error) {
	i, err := gi.getCachedIdentity(ctx, repo, DeletedIdentity)
	if i != nil || err != nil {
		return i, err
	}
	i, err = repo.Identities().NewRaw(ctx,
		"Ghost",
		"ghost@example.com",
		DeletedIdentity,
		"",
		nil,
		map[string]string{
			// because Gitea
			metaKeyGiteaLogin:       DeletedIdentity,
			metaKeyGiteaScopedLogin: scopedLogin(gi.conf[confKeyBaseURL], DeletedIdentity),
		},
	)
	if err != nil {
		return nil, err
	}
	gi.sendImportResult(ctx, core.NewImportIdentity(i.Id()))
	return i, nil
}
