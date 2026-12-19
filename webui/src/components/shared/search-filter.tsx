import {
  autoUpdate,
  flip,
  FloatingFocusManager,
  offset,
  shift,
  useClick,
  useDismiss,
  useFloating,
  useInteractions,
  useListNavigation,
  useRole,
} from "@floating-ui/react";
import { ChevronDown, X } from "lucide-react";
import { useId, useMemo, useRef, useState, type ReactNode } from "react";

import { Button } from "@/components/ui/button";
import * as Listbox from "@/components/ui/listbox";
import { cn } from "@/lib/utils";

export function filterButtonClass(active: boolean) {
  return cn(
    "flex min-w-0 max-w-full items-center gap-1 rounded-md px-2 py-2 text-sm font-medium sm:gap-1.5 sm:px-3 sm:py-1.5 transition-colors",
    active
      ? "bg-accent text-accent-foreground"
      : "text-muted-foreground hover:bg-accent/50 hover:text-foreground",
  );
}

interface FilterOption {
  key: string;
  selected: boolean;
  content: ReactNode;
  onSelect: () => void;
}

interface SearchFilterProps {
  name: string;
  listName?: string;
  children: ReactNode;
  multiple?: boolean;
  getOptions: (query: string) => { options: FilterOption[]; hint?: string };
  onClear?: () => void;
  /** The options are still loading, rather than there being none. */
  loading?: boolean;
  /** Loads the options again. Given when loading them failed. */
  onRetry?: () => void;
}

// The filter supplies its ranking and selection rules. Both pointer and keyboard
// selection go through the same path, including dismissing single-select filters.
export function SearchFilter({
  name,
  listName = name,
  children,
  multiple = false,
  getOptions,
  onClear,
  loading = false,
  onRetry,
}: SearchFilterProps) {
  const [open, setOpen] = useState(false);
  const [search, setSearch] = useState("");
  const [activeKey, setActiveKey] = useState<string | null>(null);
  const searchRef = useRef<HTMLInputElement>(null);
  const elementsRef = useRef<(HTMLElement | null)[]>([]);
  const listId = useId();
  const searchLabel = `Search ${listName.toLowerCase()}`;
  const { options, hint } = useMemo(
    () => (open ? getOptions(search.trim().toLowerCase()) : { options: [] }),
    [open, getOptions, search],
  );

  // Selected options may move to the top. Only Floating UI needs the index.
  const index = options.findIndex((option) => option.key === activeKey);
  const firstMatch = search.trim() && options.length ? 0 : null;
  const activeIndex = index >= 0 ? index : firstMatch;
  const activeOption = activeIndex === null ? undefined : options[activeIndex];

  function changeOpen(next: boolean) {
    setOpen(next);
    if (!next) {
      setSearch("");
      setActiveKey(null);
    }
  }

  function select(option: FilterOption) {
    option.onSelect();
    if (multiple) setActiveKey(option.key);
    else changeOpen(false);
  }

  const { refs, floatingStyles, context } = useFloating({
    open,
    onOpenChange: changeOpen,
    whileElementsMounted: autoUpdate,
    placement: "bottom-end",
    middleware: [offset(4), flip(), shift({ padding: 8 })],
  });
  const click = useClick(context);
  const dismiss = useDismiss(context);
  const role = useRole(context, { role: "dialog" });
  const listNav = useListNavigation(context, {
    listRef: elementsRef,
    activeIndex,
    onNavigate: (i) => setActiveKey(i === null ? null : (options[i]?.key ?? null)),
    loop: true,
    virtual: true,
    focusItemOnOpen: false,
  });
  const { getReferenceProps, getFloatingProps, getItemProps } = useInteractions([
    click,
    dismiss,
    role,
    listNav,
  ]);

  // Virtual navigation belongs to the search input. Strip the list attributes
  // Floating UI otherwise puts on the dialog and trigger.
  return (
    <>
      <button
        type="button"
        ref={refs.setReference}
        className={filterButtonClass(!!onClear)}
        {...getReferenceProps()}
        aria-activedescendant={undefined}
      >
        {children}
        <ChevronDown className="size-3" />
      </button>
      {open && (
        <FloatingFocusManager context={context} modal={false} initialFocus={searchRef}>
          <Listbox.Content
            aria-label={name}
            // oxlint-disable-next-line react/refs -- floating-ui's ref setter, not a .current read
            ref={refs.setFloating}
            style={floatingStyles}
            {...getFloatingProps()}
            aria-orientation={undefined}
            aria-activedescendant={undefined}
          >
            <Listbox.Search
              ref={searchRef}
              role="combobox"
              aria-expanded="true"
              aria-controls={listId}
              aria-autocomplete="list"
              aria-label={searchLabel}
              placeholder={`${searchLabel}…`}
              value={search}
              onChange={(event) => {
                setSearch(event.target.value);
                setActiveKey(null);
              }}
              onKeyDown={(event) => {
                if (event.key !== "Enter" || event.nativeEvent.isComposing || !activeOption) return;
                event.preventDefault();
                select(activeOption);
              }}
              aria-activedescendant={activeIndex === null ? undefined : `${listId}-${activeIndex}`}
            />
            <Listbox.ScrollArea
              id={listId}
              role="listbox"
              aria-label={listName}
              aria-multiselectable={multiple || undefined}
            >
              {!options.length && !loading && !onRetry && (
                <Listbox.Empty>No {listName.toLowerCase()} found</Listbox.Empty>
              )}
              {options.map((option, i) => (
                <Listbox.Item
                  key={option.key}
                  id={`${listId}-${i}`}
                  ref={(el) => {
                    elementsRef.current[i] = el;
                  }}
                  active={activeIndex === i}
                  selected={option.selected}
                  tabIndex={-1}
                  {...getItemProps({ onClick: () => select(option) })}
                >
                  {option.content}
                </Listbox.Item>
              ))}
            </Listbox.ScrollArea>
            {/* outside the listbox, which may only hold options */}
            {(loading || onRetry) && (
              <Listbox.Empty role="status">
                {onRetry
                  ? `Couldn’t load ${listName.toLowerCase()}`
                  : `Loading ${listName.toLowerCase()}…`}
              </Listbox.Empty>
            )}
            {onRetry && (
              <Button
                variant="outline"
                size="sm"
                className="mx-auto mb-3"
                onClick={() => {
                  // the button goes away while loading
                  searchRef.current?.focus();
                  onRetry();
                }}
              >
                Retry
              </Button>
            )}
            {hint && (
              <div className="text-muted-foreground px-2 py-1.5 text-center text-xs">{hint}</div>
            )}
            {onClear && (
              <Listbox.Footer>
                <Listbox.FooterButton
                  onClick={() => {
                    onClear();
                    if (multiple) searchRef.current?.focus();
                    else changeOpen(false);
                  }}
                >
                  <X className="size-3" />
                  Clear {name.toLowerCase()}
                </Listbox.FooterButton>
              </Listbox.Footer>
            )}
          </Listbox.Content>
        </FloatingFocusManager>
      )}
    </>
  );
}
