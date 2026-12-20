import { useMutation } from "@apollo/client/react";
import {
  autoUpdate,
  useFloating,
  useClick,
  useDismiss,
  useRole,
  useListNavigation,
  useInteractions,
  offset,
  flip,
  FloatingFocusManager,
} from "@floating-ui/react";
import { Settings2 } from "lucide-react";
import { useEffect, useRef, useState } from "react";

import { LabelChangeStatus } from "@/__generated__/enums";
import type { FragmentType } from "@/__generated__/fragment-masking";
import { graphql } from "@/__generated__/gql";
import { BugDetailDocument } from "@/__generated__/graphql";
import { LabelBadge, LABEL_FIELDS_FRAGMENT } from "@/components/shared/label-badge";
import { SectionHeading } from "@/components/shared/section-heading";
import { Button } from "@/components/ui/button";
import * as Listbox from "@/components/ui/listbox";
import { toastManager } from "@/components/ui/toast";
import { useAuth } from "@/lib/auth";

const BUG_CHANGE_LABELS_MUTATION = graphql(`
  mutation BugChangeLabels($input: BugChangeLabelInput!) {
    bugChangeLabels(input: $input) {
      bug {
        id
        labels {
          name
          ...LabelFields
        }
      }
      results {
        label {
          name
        }
        status
      }
    }
  }
`);

/** A label as the picker shows it: its name and colour, and its badge. */
type PickerLabel = { name: string; color: { R: number; G: number; B: number } } & FragmentType<
  typeof LABEL_FIELDS_FRAGMENT
>;

interface LabelEditorProps {
  bugPrefix: string;
  currentLabels: PickerLabel[];
  repo: string;
  /** The labels the repository allows to add, undefined until loaded. */
  validLabels: PickerLabel[] | undefined;
  /** Loads the valid labels again. Given when loading them failed. */
  onRetry?: () => void;
}

// Gear-icon popover in the BugDetailPage sidebar for adding/removing labels.
// Lists the valid labels of the repo, and those of the bug that the repo no
// longer allows, which can be removed but not added back; the labels toggled
// while it is open are applied together by a single bugChangeLabels when it
// closes.  Hidden in read-only mode, and until the valid labels are loaded, as
// those of the bug would all look no longer allowed.
export function LabelEditor({
  bugPrefix,
  currentLabels,
  repo,
  validLabels,
  onRetry,
}: LabelEditorProps) {
  const { user } = useAuth(repo);
  const [changeLabels, { loading: saving }] = useMutation(BUG_CHANGE_LABELS_MUTATION, {
    refetchQueries: [BugDetailDocument],
    errorPolicy: "all",
  });

  const currentNames = new Set(currentLabels.map((l) => l.name));

  // A label of the bug missing from the valid ones is no longer allowed: listed
  // while the bug has it, so that it can be removed, it is never added.
  const allowedNames = new Set(validLabels?.map((l) => l.name));
  const options = [
    ...(validLabels ?? []),
    ...currentLabels.filter((l) => !allowedNames.has(l.name)),
  ].toSorted((a, b) => (a.name < b.name ? -1 : a.name > b.name ? 1 : 0));

  // whether each label toggled is wanted, so that applying them leaves the
  // labels others changed meanwhile as they are
  const [toggled, setToggled] = useState<ReadonlyMap<string, boolean>>(new Map());
  const isSelected = (name: string) => toggled.get(name) ?? currentNames.has(name);

  function toggleLabel(name: string) {
    setToggled((prev) => new Map(prev).set(name, !(prev.get(name) ?? currentNames.has(name))));
  }

  function applyLabels() {
    const wanted = [...toggled];
    const added = wanted.filter(([name, on]) => on && !currentNames.has(name)).map(([n]) => n);
    const removed = wanted.filter(([name, on]) => !on && currentNames.has(name)).map(([n]) => n);
    // cleared now rather than on success, to keep the toggles made meanwhile
    // out of this change
    setToggled(new Map());
    if (added.length === 0 && removed.length === 0) return;
    void changeLabels({
      variables: { input: { prefix: bugPrefix, repoRef: repo, added, Removed: removed } },
    }).then((result) => {
      if (result.error) {
        // back for the next opening, unless toggled again meanwhile
        setToggled((prev) => new Map([...wanted, ...prev]));
        toastManager.add({ title: "Failed to save the labels", description: result.error.message });
        return;
      }
      // the repo stopped allowing them since the valid labels were loaded
      const refused = (result.data?.bugChangeLabels.results ?? []).flatMap((r) =>
        r?.status === LabelChangeStatus.NotAllowed ? [r.label.name] : [],
      );
      if (refused.length > 0) {
        toastManager.add({
          title: "Some labels weren't added",
          description: `Not allowed by the repository: ${refused.join(", ")}`,
        });
      }
    });
  }

  // Leaving the bug with the picker open applies its choices, like closing it
  // does.  Through a ref to the latest applyLabels: the one of the first render
  // knows no choices.
  const applyOnLeave = useRef(applyLabels);
  useEffect(() => {
    applyOnLeave.current = applyLabels;
  });
  useEffect(
    () => () => {
      applyOnLeave.current();
    },
    [],
  );

  // floating-ui state
  const [open, setOpen] = useState(false);
  const [activeIndex, setActiveIndex] = useState<number | null>(null);
  const elementsRef = useRef<(HTMLElement | null)[]>([]);

  const { refs, floatingStyles, context } = useFloating({
    whileElementsMounted: autoUpdate,
    open,
    onOpenChange: (next) => {
      setOpen(next);
      if (!next) applyLabels();
    },
    placement: "bottom-end",
    middleware: [offset(4), flip()],
  });

  const click = useClick(context);
  const dismiss = useDismiss(context);
  const role = useRole(context, { role: "listbox" });
  const listNav = useListNavigation(context, {
    listRef: elementsRef,
    activeIndex,
    onNavigate: setActiveIndex,
    loop: true,
  });

  const { getReferenceProps, getFloatingProps, getItemProps } = useInteractions([
    click,
    dismiss,
    role,
    listNav,
  ]);

  return (
    <div>
      <div className="mb-2 flex items-center justify-between">
        <SectionHeading className="mb-0">Labels</SectionHeading>
        {user && validLabels && options.length > 0 && (
          <button
            ref={refs.setReference}
            // one change at a time, so that a failed one restores no stale choice
            disabled={saving}
            aria-label="Edit labels"
            className="text-muted-foreground hover:text-foreground -my-1 flex size-7 items-center justify-center rounded-sm disabled:opacity-50"
            {...getReferenceProps()}
          >
            <Settings2 className="size-3.5" />
          </button>
        )}
      </div>

      {open && (
        <FloatingFocusManager context={context} modal={false}>
          <Listbox.Content
            // oxlint-disable-next-line react/refs -- floating-ui's ref setter, not a .current read
            ref={refs.setFloating}
            style={floatingStyles}
            aria-label="Apply labels"
            aria-multiselectable="true"
            className="w-56"
            {...getFloatingProps()}
          >
            <div className="text-muted-foreground mb-1 px-3 pt-2 text-xs font-medium">
              Apply labels
            </div>
            <Listbox.ScrollArea>
              {options.map((label, i) => {
                const active = isSelected(label.name);
                const allowed = allowedNames.has(label.name);
                return (
                  <Listbox.Item
                    key={label.name}
                    ref={(el) => {
                      elementsRef.current[i] = el;
                    }}
                    active={activeIndex === i}
                    selected={active}
                    title={
                      allowed
                        ? undefined
                        : "No longer allowed: once removed, it can't be added back"
                    }
                    tabIndex={activeIndex === i ? 0 : -1}
                    {...getItemProps({
                      onClick: () => toggleLabel(label.name),
                    })}
                  >
                    <span
                      className={`size-2 rounded-full border-2 transition-colors ${
                        active ? "border-transparent" : "border-muted-foreground/40 bg-transparent"
                      }`}
                      style={
                        active
                          ? {
                              backgroundColor: `rgb(${label.color.R},${label.color.G},${label.color.B})`,
                            }
                          : {}
                      }
                    />
                    <LabelBadge label={label} />
                    {!allowed && <span className="text-muted-foreground text-xs">not allowed</span>}
                  </Listbox.Item>
                );
              })}
            </Listbox.ScrollArea>
          </Listbox.Content>
        </FloatingFocusManager>
      )}

      {currentLabels.length === 0 ? (
        <p className="text-muted-foreground text-sm">None yet</p>
      ) : (
        <div className="flex flex-wrap gap-1">
          {currentLabels.map((label) => (
            <LabelBadge key={label.name} label={label} />
          ))}
        </div>
      )}

      {user && onRetry && (
        <div
          role="status"
          className="text-muted-foreground mt-2 flex items-center justify-between gap-2 text-sm"
        >
          Couldn’t load the labels to choose from
          <Button variant="outline" size="sm" onClick={onRetry}>
            Retry
          </Button>
        </div>
      )}
    </div>
  );
}
