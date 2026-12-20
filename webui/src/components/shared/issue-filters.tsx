import {
  autoUpdate,
  useFloating,
  useClick,
  useDismiss,
  useRole,
  useListNavigation,
  useTypeahead,
  useInteractions,
  offset,
  flip,
  shift,
  FloatingFocusManager,
} from "@floating-ui/react";
import { ArrowUpDown, ChevronDown, Tag, User } from "lucide-react";
import { useMemo, useRef, useState } from "react";

import type { FragmentType } from "@/__generated__/fragment-masking";
import { LabelBadge, LABEL_FIELDS_FRAGMENT } from "@/components/shared/label-badge";
import { Avatar, AvatarFallback, AvatarImage } from "@/components/ui/avatar";
import * as Listbox from "@/components/ui/listbox";
import { useAuth } from "@/lib/auth";
import { authorQueryValue, SORT_OPTIONS, type SortValue } from "@/lib/query-utils";
import { cn } from "@/lib/utils";

import { filterButtonClass, SearchFilter } from "./search-filter";

// Max authors shown in the non-searching state. We intentionally cap this to
// avoid a giant list — the current-user + recently-seen pattern covers the
// common case; typing to search handles the rest.
const INITIAL_AUTHOR_LIMIT = 8;

export type { SortValue } from "@/lib/query-utils";

export type LabelItem = {
  name: string;
  color: { R: number; G: number; B: number };
} & FragmentType<typeof LABEL_FIELDS_FRAGMENT>;

export interface IdentityItem {
  id: string;
  humanId: string;
  name?: string | null;
  email?: string | null;
  login?: string | null;
  displayName: string;
  avatarUrl?: string | null;
}

interface IssueFiltersProps {
  repo: string;
  /** undefined until loaded */
  labels: readonly LabelItem[] | undefined;
  /** Loads the labels again. Given when loading them failed. */
  onRetryLabels?: () => void;
  /** undefined until loaded */
  identities: readonly IdentityItem[] | undefined;
  /** Loads the identities again. Given when loading them failed. */
  onRetryIdentities?: () => void;
  selectedLabels: string[];
  onLabelsChange: (labels: string[]) => void;
  selectedAuthorId: string | null;
  /** The author being filtered on as written in the query, shown when no identity matches it */
  selectedAuthorQuery?: string | null;
  onAuthorChange: (humanId: string | null, queryValue: string | null) => void;
  /** humanIds of authors appearing in the current bug list, used to rank the initial suggestions */
  recentAuthorIds?: string[];
  sort: SortValue;
  onSortChange: (sort: SortValue) => void;
}

export function IssueFilters({
  repo,
  labels,
  onRetryLabels,
  identities,
  onRetryIdentities,
  selectedLabels,
  onLabelsChange,
  selectedAuthorId,
  selectedAuthorQuery = null,
  onAuthorChange,
  recentAuthorIds = [],
  sort,
  onSortChange,
}: IssueFiltersProps) {
  const { user } = useAuth(repo);

  const validLabels = useMemo(
    () => (labels ?? []).toSorted((a, b) => a.name.localeCompare(b.name)),
    [labels],
  );

  const allIdentities = useMemo(
    () => (identities ?? []).toSorted((a, b) => a.displayName.localeCompare(b.displayName)),
    [identities],
  );

  const selectedAuthorIdentity = allIdentities.find((i) => i.humanId === selectedAuthorId);

  return (
    <div className="flex flex-wrap items-center gap-1">
      <LabelFilter
        validLabels={validLabels}
        loading={!labels && !onRetryLabels}
        onRetry={onRetryLabels}
        selectedLabels={selectedLabels}
        onLabelsChange={onLabelsChange}
      />
      <AuthorFilter
        allIdentities={allIdentities}
        loading={!identities && !onRetryIdentities}
        onRetry={onRetryIdentities}
        selectedAuthorId={selectedAuthorId}
        selectedAuthorQuery={selectedAuthorQuery}
        selectedAuthorIdentity={selectedAuthorIdentity}
        onAuthorChange={onAuthorChange}
        recentAuthorIds={recentAuthorIds}
        currentUserId={user?.id ?? null}
      />
      <SortFilter sort={sort} onSortChange={onSortChange} />
    </div>
  );
}

// ── Sort filter ──────────────────────────────────────────────────────────────

function SortFilter({
  sort,
  onSortChange,
}: {
  sort: SortValue;
  onSortChange: (sort: SortValue) => void;
}) {
  const [open, setOpen] = useState(false);
  const [activeIndex, setActiveIndex] = useState<number | null>(null);
  const selectedIndex = SORT_OPTIONS.findIndex((o) => o.value === sort);

  const elementsRef = useRef<(HTMLElement | null)[]>([]);
  // the typeahead labels, fixed like the options
  const labelsRef = useRef<(string | null)[]>(SORT_OPTIONS.map((o) => o.label));

  const { refs, floatingStyles, context } = useFloating({
    whileElementsMounted: autoUpdate,
    open,
    onOpenChange: setOpen,
    placement: "bottom-end",
    middleware: [offset(4), flip(), shift({ padding: 8 })],
  });

  const click = useClick(context);
  const dismiss = useDismiss(context);
  const role = useRole(context, { role: "listbox" });
  const listNav = useListNavigation(context, {
    listRef: elementsRef,
    activeIndex,
    selectedIndex,
    onNavigate: setActiveIndex,
    loop: true,
  });
  const typeahead = useTypeahead(context, {
    listRef: labelsRef,
    activeIndex,
    onMatch: setActiveIndex,
  });

  const { getReferenceProps, getFloatingProps, getItemProps } = useInteractions([
    click,
    dismiss,
    role,
    listNav,
    typeahead,
  ]);

  const sortLabel = SORT_OPTIONS[selectedIndex]?.label ?? "Sort";

  function handleSelect(index: number) {
    const opt = SORT_OPTIONS[index];
    if (opt) {
      onSortChange(opt.value);
      setOpen(false);
    }
  }

  return (
    <>
      <button
        ref={refs.setReference}
        aria-label={`Sort by ${sortLabel}`}
        className={cn(filterButtonClass(sort !== "creation-desc"), "whitespace-nowrap")}
        {...getReferenceProps()}
      >
        <ArrowUpDown className="hidden size-3.5 sm:block" />
        {sortLabel}
        <ChevronDown className="size-3" />
      </button>

      {open && (
        <FloatingFocusManager context={context} modal={false}>
          <Listbox.Content
            aria-label="Sort issues"
            // oxlint-disable-next-line react/refs -- floating-ui's ref setter, not a .current read
            ref={refs.setFloating}
            style={floatingStyles}
            {...getFloatingProps()}
          >
            <Listbox.ScrollArea>
              {SORT_OPTIONS.map((opt, i) => {
                return (
                  <Listbox.Item
                    key={opt.value}
                    ref={(el) => {
                      elementsRef.current[i] = el;
                    }}
                    active={activeIndex === i}
                    selected={sort === opt.value}
                    tabIndex={activeIndex === i ? 0 : -1}
                    className="whitespace-nowrap"
                    {...getItemProps({
                      onClick: () => handleSelect(i),
                    })}
                  >
                    {opt.label}
                  </Listbox.Item>
                );
              })}
            </Listbox.ScrollArea>
          </Listbox.Content>
        </FloatingFocusManager>
      )}
    </>
  );
}

// ── Label filter ─────────────────────────────────────────────────────────────

function LabelFilter({
  validLabels,
  loading,
  onRetry,
  selectedLabels,
  onLabelsChange,
}: {
  validLabels: readonly LabelItem[];
  loading: boolean;
  onRetry: (() => void) | undefined;
  selectedLabels: string[];
  onLabelsChange: (labels: string[]) => void;
}) {
  const count = selectedLabels.length;
  function getOptions(query: string) {
    const selected = new Set(selectedLabels);
    const matches = validLabels.filter((label) => label.name.toLowerCase().includes(query));
    const ordered = [
      ...matches.filter((label) => selected.has(label.name)),
      ...matches.filter((label) => !selected.has(label.name)),
    ];
    return {
      options: ordered.map((label) => {
        const active = selected.has(label.name);
        return {
          key: label.name,
          selected: active,
          onSelect: () =>
            onLabelsChange(
              active
                ? selectedLabels.filter((name) => name !== label.name)
                : [...selectedLabels, label.name],
            ),
          content: (
            <>
              <span
                className="size-2 shrink-0 rounded-full"
                style={{
                  backgroundColor: `rgb(${label.color.R},${label.color.G},${label.color.B})`,
                  opacity: active ? 1 : 0.35,
                }}
              />
              <LabelBadge label={label} />
            </>
          ),
        };
      }),
    };
  }

  return (
    <SearchFilter
      name="Labels"
      multiple
      onClear={count ? () => onLabelsChange([]) : undefined}
      getOptions={getOptions}
      loading={loading}
      onRetry={onRetry}
    >
      <Tag className="hidden size-3.5 sm:block" />
      Labels
      {count > 0 && (
        <>
          <span className="bg-muted rounded-full px-1.5 py-0.5 text-xs leading-none">{count}</span>
          <span className="sr-only">selected</span>
        </>
      )}
    </SearchFilter>
  );
}

// ── Author filter ────────────────────────────────────────────────────────────

function AuthorFilter({
  allIdentities,
  loading,
  onRetry,
  selectedAuthorId,
  selectedAuthorQuery,
  selectedAuthorIdentity,
  onAuthorChange,
  recentAuthorIds,
  currentUserId,
}: {
  allIdentities: readonly IdentityItem[];
  loading: boolean;
  onRetry: (() => void) | undefined;
  selectedAuthorId: string | null;
  selectedAuthorQuery: string | null;
  selectedAuthorIdentity: IdentityItem | undefined;
  onAuthorChange: (humanId: string | null, queryValue: string | null) => void;
  recentAuthorIds: string[];
  currentUserId: string | null;
}) {
  function initialAuthors() {
    // Pin the current user, selected author and recent authors, then fill alphabetically.
    const authors = new Map<string, IdentityItem>();
    function add(identity: IdentityItem | undefined) {
      if (identity) authors.set(identity.id, identity);
    }
    add(allIdentities.find((i) => i.id === currentUserId));
    add(selectedAuthorIdentity);
    for (const id of recentAuthorIds) {
      if (authors.size >= INITIAL_AUTHOR_LIMIT) break;
      add(allIdentities.find((i) => i.humanId === id));
    }
    for (const identity of allIdentities) {
      if (authors.size >= INITIAL_AUTHOR_LIMIT) break;
      add(identity);
    }
    return [...authors.values()];
  }

  function getOptions(query: string) {
    const matches = query
      ? allIdentities.filter((i) =>
          [i.displayName, i.name, i.login, i.email].some((field) =>
            field?.toLowerCase().includes(query),
          ),
        )
      : initialAuthors();
    const remaining = allIdentities.length - matches.length;
    return {
      hint: !query && remaining ? `${remaining} more — type to search` : undefined,
      options: matches.map((identity) => {
        const active = selectedAuthorId === identity.humanId;
        return {
          key: identity.id,
          selected: active,
          onSelect: () =>
            onAuthorChange(
              active ? null : identity.humanId,
              active ? null : authorQueryValue(identity),
            ),
          content: (
            <>
              <Avatar aria-hidden="true" className="size-5 shrink-0">
                <AvatarImage src={identity.avatarUrl ?? undefined} alt={identity.displayName} />
                <AvatarFallback className="text-[8px]">
                  {identity.displayName.slice(0, 2).toUpperCase()}
                </AvatarFallback>
              </Avatar>
              <div className="min-w-0 flex-1 text-left">
                <div className="truncate">{identity.displayName}</div>
                {identity.login && identity.login !== identity.displayName && (
                  <div className="text-muted-foreground truncate text-xs">@{identity.login}</div>
                )}
              </div>
            </>
          ),
        };
      }),
    };
  }

  return (
    <SearchFilter
      name="Author"
      listName="Authors"
      onClear={
        selectedAuthorId || selectedAuthorQuery ? () => onAuthorChange(null, null) : undefined
      }
      getOptions={getOptions}
      loading={loading}
      onRetry={onRetry}
    >
      {selectedAuthorIdentity ? (
        <>
          <Avatar aria-hidden="true" className="size-4">
            <AvatarImage
              src={selectedAuthorIdentity.avatarUrl ?? undefined}
              alt={selectedAuthorIdentity.displayName}
            />
            <AvatarFallback className="text-[8px]">
              {selectedAuthorIdentity.displayName.slice(0, 2).toUpperCase()}
            </AvatarFallback>
          </Avatar>
          <span className="sr-only">Author:</span>
          <span className="truncate">{selectedAuthorIdentity.displayName}</span>
        </>
      ) : (
        <>
          <User className="hidden size-3.5 sm:block" />
          {selectedAuthorQuery ? (
            <>
              <span className="sr-only">Author:</span>
              <span className="truncate">{selectedAuthorQuery}</span>
            </>
          ) : (
            "Author"
          )}
        </>
      )}
    </SearchFilter>
  );
}
