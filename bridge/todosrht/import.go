package todosrht

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/git-bug/git-bug/bridge/core"
	"github.com/git-bug/git-bug/bridge/core/auth"
	"github.com/git-bug/git-bug/cache"
	"github.com/git-bug/git-bug/entities/bug"
	"github.com/git-bug/git-bug/entities/common"
	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/util/text"
)

// todosrhtImporter implement the Importer interface
type todosrhtImporter struct {
	conf core.Configuration

	client TodosrhtClient

	// send only channel
	out chan<- core.ImportResult
}

// Init .
func (ji *todosrhtImporter) Init(ctx context.Context, repo *cache.RepoCache, conf core.Configuration) error {
	ji.conf = conf
	ji.client = nil

	creds, err := auth.List(repo,
		auth.WithTarget(target),
		auth.WithKind(auth.KindToken),
		auth.WithMeta(auth.MetaKeyLogin, conf[confKeyDefaultLogin]),
		auth.WithMeta(auth.MetaKeyBaseURL, conf[confKeyBaseUrl]),
	)
	if err != nil {
		return err
	}

	if len(creds) == 0 {
		return ErrMissingCredentials
	}

	tokenCred, ok := creds[0].(*auth.Token)
	if !ok {
		return fmt.Errorf("expected token credential, got %T", creds[0])
	}

	ji.client = NewTodoSClient(ctx, conf[confKeyBaseUrl], tokenCred.Value)

	return nil
}

// ImportAll iterate over all the configured repository issues and ensure the
// creation of the missing issues / timeline items / edits / label events ...
func (ji *todosrhtImporter) ImportAll(ctx context.Context, repo *cache.RepoCache, since time.Time) (<-chan core.ImportResult, error) {
	out := make(chan core.ImportResult)
	ji.out = out

	go func() {
		defer close(ji.out)

		trackerName := ji.conf[confKeyTrackerName]
		tracker, err := ji.client.GetTracker(ctx, trackerName)
		if err != nil {
			ji.out <- core.NewImportError(fmt.Errorf("failed to get tracker: %w", err), "")
			return
		}

		if tracker == nil {
			ji.out <- core.NewImportError(fmt.Errorf("tracker '%s' not found", trackerName), "")
			return
		}
		trackerName, err = tracker.CanonicalName()
		if err != nil {
			ji.out <- core.NewImportError(fmt.Errorf("failed to identify tracker: %w", err), "")
			return
		}
		ji.conf[confKeyTrackerName] = trackerName

		var cursor *string
		for {
			tickets, nextCursor, err := ji.client.GetTickets(ctx, trackerName, cursor)
			if err != nil {
				ji.out <- core.NewImportError(fmt.Errorf("failed to get tickets: %w", err), "")
				return
			}

			for _, ticket := range tickets {
				// Filter by since time
				if ticket.Updated.Unix() < since.Unix() {
					ji.out <- core.NewImportNothing(entity.Id(fmt.Sprintf("%d", ticket.Id)), "ticket updated before since date")
					continue
				}

				b, created, err := ji.ensureIssue(ctx, repo, ticket)
				if err != nil {
					ji.out <- core.NewImportError(fmt.Errorf("failed to ensure issue for ticket %d: %w", ticket.Id, err), "")
					continue
				}

				var allEvents []Event
				var eventCursor *string
				eventsComplete := true
				for {
					events, nextEventCursor, err := ji.client.GetEvents(ctx, trackerName, ticket.Id, eventCursor)
					if err != nil {
						ji.out <- core.NewImportError(fmt.Errorf("failed to get events for ticket %d: %w", ticket.Id, err), b.Id())
						eventsComplete = false
						break
					}
					allEvents = append(allEvents, events...)

					if nextEventCursor == nil || *nextEventCursor == "" {
						break
					}
					eventCursor = nextEventCursor
				}

				// Establish chronological order before applying stateful changes
				sort.SliceStable(allEvents, func(i, j int) bool {
					if !time.Time(allEvents[i].Created).Equal(time.Time(allEvents[j].Created)) {
						return time.Time(allEvents[i].Created).Before(time.Time(allEvents[j].Created))
					}
					return allEvents[i].Id < allEvents[j].Id
				})

				commentRoots := commentRootsForEvents(allEvents)
				if !eventsComplete {
					// Wait for a complete history to preserve ordering on retry.
					allEvents = nil
				}
				for _, event := range allEvents {
					if err := ji.importEvent(ctx, repo, b, event, commentRoots); err != nil {
						ji.out <- core.NewImportError(fmt.Errorf("failed to ensure event %d for ticket %d: %w", event.Id, ticket.Id, err), b.Id())
						eventsComplete = false
						break
					}
				}
				if !eventsComplete {
					if err := b.CommitAsNeeded(ctx); err != nil {
						ji.out <- core.NewImportError(fmt.Errorf("failed to commit partial import for ticket %d: %w", ticket.Id, err), b.Id())
					}
					continue
				}

				if b.NeedCommit() {
					if err := b.Commit(ctx); err != nil {
						ji.out <- core.NewImportError(fmt.Errorf("failed to commit bug for ticket %d: %w", ticket.Id, err), b.Id())
					} else if created {
						ji.out <- core.NewImportBug(b.Id())
					}
				} else if created {
					ji.out <- core.NewImportBug(b.Id())
				} else {
					ji.out <- core.NewImportNothing(b.Id(), "no new operations imported")
				}
			}

			if nextCursor == nil || *nextCursor == "" {
				break
			}
			cursor = nextCursor
		}
	}()

	return out, nil
}

// Create a bug.Person from a TODOSRHT user
func (ji *todosrhtImporter) ensurePerson(ctx context.Context, repo *cache.RepoCache, entities Entity) (*cache.IdentityCache, error) {
	var canonicalName, username, email, externalId, externalUrl string

	if entities == nil {
		return nil, fmt.Errorf("entity is nil")
	}

	// Determine the concrete type of the entity
	switch e := entities.(type) {
	case *User:
		canonicalName = e.CanonicalName
		username = e.Username
		email = e.Email
	case *ExternalUser:
		canonicalName = e.CanonicalName
		externalId = e.ExternalId
		externalUrl = e.ExternalUrl
	case *EmailAddress:
		canonicalName = e.CanonicalName
		email = e.Mailbox
		username = e.Name
	default:
		return nil, fmt.Errorf("unknown entity type %T", entities)
	}

	// The login stored on the identity must match the login used to configure
	// the bridge (a plain username, without the "~" of the canonical name),
	// otherwise the exporter can't map credentials to imported identities.
	login := canonicalName
	if _, ok := entities.(*User); ok && username != "" {
		login = username
	}

	// Look first in the cache
	i, err := repo.Identities().ResolveMatcher(ctx, func(excerpt *cache.IdentityExcerpt) bool {
		return excerpt.ImmutableMetadata[identityLoginKey(ji.conf[confKeyBaseUrl])] == login ||
			(excerpt.ImmutableMetadata[metaKeyTodoSourceHutBaseUrl] == ji.conf[confKeyBaseUrl] &&
				excerpt.ImmutableMetadata[metaKeyTodoSourceHutLogin] == login)
	})
	if err == nil {
		return i, nil
	}
	if entity.IsErrMultipleMatch(err) {
		return nil, err
	}

	// If not found, create a new identity
	metadata := map[string]string{
		metaKeyTodoSourceHutLogin:                 login,
		metaKeyTodoSourceHutBaseUrl:               ji.conf[confKeyBaseUrl],
		identityLoginKey(ji.conf[confKeyBaseUrl]): login,
	}
	if externalId != "" {
		metadata[metaKeyTodoSourceHutUser] = externalId
	}
	if externalUrl != "" {
		metadata["url"] = externalUrl // Store external URL if available
	}

	i, err = repo.Identities().NewRaw(ctx,
		// Use username or canonical name for display, email for email
		func() string {
			if username != "" {
				return username
			}
			return canonicalName
		}(),
		email, // Can be empty for ExternalUser
		canonicalName,
		"", // Avatar URL is not directly available in SourceHut API for now
		nil,
		metadata,
	)

	if err != nil {
		return nil, err
	}

	ji.out <- core.NewImportIdentity(i.Id())
	return i, nil
}

// Create a bug.Bug based from a TODOSRHT ticket
func (ji *todosrhtImporter) ensureIssue(ctx context.Context, repo *cache.RepoCache, ticket Ticket) (*cache.BugCache, bool, error) {
	submitter, err := ticket.GetSubmitter()
	if err != nil {
		return nil, false, fmt.Errorf("failed to parse submitter for ticket %d: %w", ticket.Id, err)
	}
	author, err := ji.ensurePerson(ctx, repo, submitter)
	if err != nil {
		return nil, false, err
	}

	b, err := repo.Bugs().ResolveMatcher(ctx, func(excerpt *cache.BugExcerpt) bool {
		if excerpt.CreateMetadata[metaKeyTodoSourceHutBaseUrl] != ji.conf[confKeyBaseUrl] {
			return false
		}

		// Locally exported bugs have the ticket ID and tracker metadata but
		// no import origin. Reuse them instead of creating a second local bug.
		origin := excerpt.CreateMetadata[core.MetaKeyOrigin]
		return (origin == "" || origin == target) &&
			excerpt.CreateMetadata[metaKeyTodoSourceHutTracker] == ji.conf[confKeyTrackerName] &&
			excerpt.CreateMetadata[metaKeyTodoSourceHutId] == fmt.Sprintf("%d", ticket.Id)
	})
	if err != nil && !entity.IsErrNotFound(err) {
		return nil, false, err
	}

	if entity.IsErrNotFound(err) {
		// New ticket, create a new bug
		b, _, err = repo.Bugs().NewRaw(
			author,
			ticket.Created.Unix(),
			text.CleanupOneLine(ticket.Subject),
			text.Cleanup(ticket.Body),
			nil,
			map[string]string{
				core.MetaKeyOrigin:          target,
				metaKeyTodoSourceHutId:      fmt.Sprintf("%d", ticket.Id),
				metaKeyTodoSourceHutTracker: ji.conf[confKeyTrackerName],
				metaKeyTodoSourceHutRef:     ticket.Ref, // Store ticket reference
				metaKeyTodoSourceHutBaseUrl: ji.conf[confKeyBaseUrl],
				metaKeyRemoteState: encodeRemoteState(remoteState{
					Subject: text.CleanupOneLine(ticket.Subject), Body: text.Cleanup(ticket.Body),
				}),
			})
		if err != nil {
			return nil, false, err
		}
		return b, true, nil
	}

	// Reconcile only changes since the last observed remote state. A local
	// difference alone is not evidence that the remote ticket was edited.
	snapshot := b.Snapshot()
	previous, err := lastRemoteState(snapshot)
	if err != nil {
		return nil, false, err
	}
	current := (remoteState{Subject: ticket.Subject, Body: ticket.Body}).normalized()
	local := remoteState{Subject: snapshot.Title}
	if len(snapshot.Comments) > 0 {
		local.Body = snapshot.Comments[0].Message
	}
	local = local.normalized()
	if current.Subject != previous.Subject && local.Subject != previous.Subject && local.Subject != current.Subject {
		return nil, false, fmt.Errorf("ticket %d has conflicting local and remote title edits; push or reconcile them before pulling", ticket.Id)
	}
	if len(snapshot.Comments) > 0 && current.Body != previous.Body && local.Body != previous.Body && local.Body != current.Body {
		return nil, false, fmt.Errorf("ticket %d has conflicting local and remote body edits; push or reconcile them before pulling", ticket.Id)
	}
	editTime := ticket.Updated.Unix()
	if editTime <= 0 {
		editTime = ticket.Created.Unix()
	}
	if editTime <= 0 {
		editTime = time.Now().Unix()
	}

	metadata := map[string]string{metaKeyTodoSourceHutId: fmt.Sprintf("ticket:%d:%d", ticket.Id, editTime)}
	changeTitle := current.Subject != previous.Subject && current.Subject != "" && current.Subject != local.Subject
	changeBody := len(snapshot.Comments) > 0 && current.Body != previous.Body && current.Body != local.Body
	if current.Subject != previous.Subject || current.Body != previous.Body {
		// SourceHut's ticket snapshot exposes no editor for title/body edits.
		// Do not misattribute these operations to the original submitter.
		author, err = ji.ensureSyncPerson(ctx, repo)
		if err != nil {
			return nil, false, err
		}
	}
	// Accepted remote edits supersede earlier pending operations for that
	// field, including whitespace-only edits and local edit/revert pairs.
	for _, op := range snapshot.Operations {
		if _, mapped := op.GetMetadata(metaKeyTodoSourceHutId); mapped {
			continue
		}
		if _, superseded := op.GetMetadata(metaKeySuperseded); superseded {
			continue
		}
		superseded := false
		switch edit := op.(type) {
		case *bug.SetTitleOperation:
			superseded = current.Subject != previous.Subject
		case *bug.EditCommentOperation:
			superseded = edit.Target == snapshot.Operations[0].Id() && current.Body != previous.Body
		}
		if superseded {
			if _, err := b.SetMetadataRaw(author, editTime, op.Id(), map[string]string{metaKeySuperseded: "true"}); err != nil {
				return nil, false, err
			}
		}
	}
	if changeTitle {
		op, err := b.SetTitleRaw(author, editTime, current.Subject, metadata)
		if err != nil {
			return nil, false, err
		}
		ji.out <- core.NewImportTitleEdition(b.Id(), op.Id())
	}

	if changeBody {
		commentID, _, err := b.EditCreateCommentRaw(author, editTime, current.Body, metadata)
		if err != nil {
			return nil, false, err
		}
		ji.out <- core.NewImportCommentEdition(b.Id(), commentID)
	}
	encoded := encodeRemoteState(current)
	if stored, _ := remoteStateCheckpoint(b.Snapshot()); stored != encoded {
		operations := b.Snapshot().Operations
		if _, err := b.SetMetadataRaw(author, editTime, operations[len(operations)-1].Id(), map[string]string{metaKeyRemoteState: encoded}); err != nil {
			return nil, false, err
		}
	}

	return b, false, nil
}

func (ji *todosrhtImporter) ensureSyncPerson(ctx context.Context, repo *cache.RepoCache) (*cache.IdentityCache, error) {
	const key = "todosrht-sync-instance"
	baseURL := ji.conf[confKeyBaseUrl]
	person, err := repo.Identities().ResolveMatcher(ctx, func(excerpt *cache.IdentityExcerpt) bool {
		return excerpt.ImmutableMetadata[key] == baseURL
	})
	if err == nil || !entity.IsErrNotFound(err) {
		return person, err
	}
	person, err = repo.Identities().NewRaw(ctx, "SourceHut synchronization", "", "", "", nil, map[string]string{key: baseURL})
	if err == nil {
		ji.out <- core.NewImportIdentity(person.Id())
	}
	return person, err
}

func hasOperationWithMetadata(b *cache.BugCache, key string, values ...string) bool {
	for _, op := range b.Snapshot().AllOperations() {
		if _, ok := op.(*bug.CreateOperation); ok {
			continue // Creation metadata contains a ticket ID, not an event ID.
		}
		if val, ok := op.GetMetadata(key); ok {
			for _, target := range values {
				if val == target {
					return true
				}
			}
		}
	}
	return false
}

// ensureEvent processes a SourceHut event and creates corresponding git-bug operations.
func (ji *todosrhtImporter) ensureEvent(ctx context.Context, repo *cache.RepoCache, b *cache.BugCache, event Event) error {
	return ji.importEvent(ctx, repo, b, event, make(map[string]string))
}

// commentKey identifies a revision using the fields exposed by SourceHut's
// Comment type, which has no ID of its own.
func commentKey(c *Comment) (string, error) {
	var author struct {
		CanonicalName string `json:"canonicalName"`
	}
	if c.Author == nil {
		return "", fmt.Errorf("comment author is nil")
	}
	if err := json.Unmarshal(*c.Author, &author); err != nil {
		return "", err
	}
	return author.CanonicalName + "\x00" + c.Text, nil
}

const ambiguousCommentRoot = "ambiguous"

// SourceHut exposes no stable ID on Comment or supersededBy. If several
// comments have the same author/text, retain them rather than guess which
// event is a revision and lose an independent comment.
func commentRootsForEvents(events []Event) map[string]string {
	roots := make(map[string]string)
	counts := make(map[string]int)
	for _, event := range events {
		changes, err := event.GetChanges()
		if err != nil {
			continue // importEvent reports this error in chronological order.
		}
		for _, change := range changes {
			if comment, ok := change.(*Comment); ok {
				key, err := commentKey(comment)
				if err != nil {
					continue
				}
				counts[key]++
				if counts[key] > 1 {
					roots[key] = ambiguousCommentRoot
				}
			}
		}
	}
	return roots
}

func (ji *todosrhtImporter) importEvent(ctx context.Context, repo *cache.RepoCache, b *cache.BugCache, event Event, commentRoots map[string]string) error {
	if _, exported := b.Snapshot().GetCreateMetadata(exportedEventKey(event.Id)); exported {
		return nil
	}
	changes, err := event.GetChanges()
	if err != nil {
		return err
	}

	for i, change := range changes {
		changeID := fmt.Sprintf("%d:%d", event.Id, i)
		legacyID := fmt.Sprintf("%d", event.Id)
		ambiguousRevision := false
		// Build revision links even for already imported events, so a later
		// revision can edit the original local comment on a subsequent pull.
		if c, ok := change.(*Comment); ok {
			key, err := commentKey(c)
			if err != nil {
				return err
			}
			root := commentRoots[key]
			if root == "" || root == ambiguousCommentRoot {
				root = changeID
			} else {
				delete(commentRoots, key) // A revision link can be consumed only once.
			}
			c.OriginalChangeID = root
			if c.SupersededBy != nil {
				nextKey, err := commentKey(c.SupersededBy)
				if err != nil {
					return err
				}
				if commentRoots[nextKey] == ambiguousCommentRoot {
					ambiguousRevision = true
				} else {
					commentRoots[nextKey] = root
				}
			}
		}
		if hasOperationWithMetadata(b, metaKeyTodoSourceHutId, changeID, legacyID) {
			continue
		}
		if ambiguousRevision {
			ji.out <- core.NewImportWarning(fmt.Errorf("ambiguous SourceHut comment revision in event %d; retaining comments separately", event.Id), b.Id())
		}

		switch c := change.(type) {
		case *Created:
			// The Created event is handled by ensureIssue when creating the bug itself.
			// We only need to ensure the author is registered if not already.
			authorEntity, err := UnmarshalEntity(c.Author)
			if err != nil {
				return err
			}
			if authorEntity == nil {
				// author can be null in some cases, just skip
				continue
			}
			_, err = ji.ensurePerson(ctx, repo, authorEntity)
			if err != nil {
				return err
			}
			// Nothing else to do: the create operation already carries the
			// ticket ID in its (immutable) metadata, and this event creates no
			// new operation, so processing it again is harmless.

		case *Comment:
			authorEntity, err := UnmarshalEntity(c.Author)
			if err != nil {
				return err
			}
			if authorEntity == nil {
				return fmt.Errorf("comment author is nil for event %d", event.Id)
			}
			author, err := ji.ensurePerson(ctx, repo, authorEntity)
			if err != nil {
				return err
			}

			// Add comment operation
			if c.OriginalChangeID != changeID {
				original, err := b.ResolveOperationWithMetadata(metaKeyTodoSourceHutId, c.OriginalChangeID)
				if err == cache.ErrNoMatchingOp {
					// Comments imported before change-level IDs used the event ID.
					eventID := strings.SplitN(c.OriginalChangeID, ":", 2)[0]
					original, err = b.ResolveOperationWithMetadata(metaKeyTodoSourceHutId, eventID)
				}
				if err != nil {
					return err
				}
				target := entity.CombineIds(b.Id(), original)
				_, err = b.EditCommentRaw(author, event.Created.Unix(), target, text.Cleanup(c.Text), map[string]string{
					metaKeyTodoSourceHutId: changeID,
				})
				if err != nil {
					return err
				}
				ji.out <- core.NewImportCommentEdition(b.Id(), target)
				continue
			}
			commentId, _, err := b.AddCommentRaw(
				author,
				event.Created.Unix(),
				text.Cleanup(c.Text),
				nil,
				map[string]string{
					metaKeyTodoSourceHutId: changeID,
				},
			)
			if err != nil {
				return err
			}
			ji.out <- core.NewImportComment(b.Id(), commentId)

		case *StatusChange:
			editorEntity, err := UnmarshalEntity(c.Editor)
			if err != nil {
				return err
			}
			if editorEntity == nil {
				return fmt.Errorf("status change editor is nil for event %d", event.Id)
			}
			editor, err := ji.ensurePerson(ctx, repo, editorEntity)
			if err != nil {
				return err
			}

			var op *bug.SetStatusOperation
			if c.NewStatus == TicketStatusResolved {
				op, err = b.CloseRaw(
					editor,
					event.Created.Unix(),
					map[string]string{
						metaKeyTodoSourceHutId: changeID,
					},
				)
			} else {
				// Assuming all other statuses map to Open, or require more granular mapping
				op, err = b.OpenRaw(
					editor,
					event.Created.Unix(),
					map[string]string{
						metaKeyTodoSourceHutId: changeID,
					},
				)
			}
			if err != nil {
				return err
			}
			ji.out <- core.NewImportStatusChange(b.Id(), op.Id())

		case *LabelUpdate:
			labelerEntity, err := UnmarshalEntity(c.Labeler)
			if err != nil {
				return err
			}
			if labelerEntity == nil {
				return fmt.Errorf("labeler is nil for event %d", event.Id)
			}
			labeler, err := ji.ensurePerson(ctx, repo, labelerEntity)
			if err != nil {
				return err
			}

			var added, removed []common.Label
			if c.EventTypeVal == EventTypeLabelAdded {
				added = []common.Label{common.Label(c.Label.Name)}
			} else if c.EventTypeVal == EventTypeLabelRemoved {
				removed = []common.Label{common.Label(c.Label.Name)}
			}

			op, err := b.ForceChangeLabelsRaw(
				labeler,
				event.Created.Unix(),
				labelsToStrings(added),
				labelsToStrings(removed),
				map[string]string{
					metaKeyTodoSourceHutId: changeID,
				},
			)
			if err != nil {
				return err
			}
			ji.out <- core.NewImportLabelChange(b.Id(), op.Id())

		case *Assignment, *UserMention, *TicketMention:
			// Persist a marker on creation metadata, since these details have
			// no equivalent state-changing operation in git-bug.
			marker := "todosrht-processed:" + changeID
			if _, ok := b.Snapshot().GetCreateMetadata(marker); ok {
				continue
			}
			author, err := ji.ensureSyncPerson(ctx, repo)
			if err != nil {
				return err
			}
			_, err = b.SetMetadataRaw(author, event.Created.Unix(), b.Snapshot().Operations[0].Id(), map[string]string{marker: "true"})
			if err != nil {
				return err
			}
			ji.out <- core.NewImportWarning(fmt.Errorf("SourceHut %s event %d has no git-bug equivalent", c.GetEventType(), event.Id), b.Id())

		default:
			ji.out <- core.NewImportWarning(
				fmt.Errorf("unhandled SourceHut event detail type: %T for event %d", c, event.Id),
				b.Id(),
			)
		}
	}
	return nil
}

func labelsToStrings(labels []common.Label) []string {
	res := make([]string, len(labels))
	for i, l := range labels {
		res[i] = string(l)
	}
	return res
}
