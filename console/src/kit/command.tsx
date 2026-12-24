import { Search } from "lucide-react";
import { type KeyboardEvent, type ReactNode, useEffect, useId, useState } from "react";
import { cx } from "./cx.ts";
import { Dialog } from "./dialog.tsx";
import { Kbd } from "./kbd.tsx";
import { useShortcut } from "./shortcuts.tsx";

export interface Command {
  id: string;
  label: string;
  group: string;
  icon?: ReactNode;
  keywords?: string[];
  keys?: string;
  run: () => void;
}

/** The commands that hold every word of a search. */
export function findCommands(commands: Command[], q: string): Command[] {
  const words = q.toLowerCase().split(/\s+/).filter(Boolean);
  return commands.filter((c) => {
    const text = [c.label, c.group, ...(c.keywords ?? [])].join(" ").toLowerCase();
    return words.every((word) => text.includes(word));
  });
}

/** Goes anywhere by name. Command K opens it, also from a text field. */
export function CommandMenu({
  commands,
  open,
  onOpenChange,
}: {
  commands: Command[];
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const id = useId();
  const [q, setQ] = useState("");
  const [at, setAt] = useState(0);
  useShortcut({
    keys: "mod+k",
    description: "Search or jump to",
    run: () => onOpenChange(!open),
  });
  useEffect(() => {
    if (!open) return;
    setQ("");
    setAt(0);
  }, [open]);
  const groups = [...Map.groupBy(findCommands(commands, q), (c) => c.group)];
  const found = groups.flatMap(([, list]) => list);
  const active = Math.min(at, found.length - 1);
  const optionId = (command?: Command) => (command ? `${id}-${command.id}` : undefined);
  const activeId = optionId(found[active]);
  useEffect(() => {
    if (activeId) document.getElementById(activeId)?.scrollIntoView({ block: "nearest" });
  }, [activeId]);
  const choose = (command?: Command) => {
    if (!command) return;
    onOpenChange(false);
    command.run();
  };
  const onKeyDown = (event: KeyboardEvent) => {
    if (event.nativeEvent.isComposing) return;
    if (event.key === "ArrowDown") setAt(Math.min(active + 1, found.length - 1));
    else if (event.key === "ArrowUp") setAt(Math.max(active - 1, 0));
    else if (event.key === "Enter") choose(found[active]);
    else return;
    event.preventDefault();
  };
  return (
    <Dialog.Root open={open} onOpenChange={onOpenChange}>
      <Dialog.Popup label="Search or jump to">
        <div className="flex h-12 items-center gap-3 border-line border-b px-4">
          <Search size={16} aria-hidden className="text-muted" />
          <input
            role="combobox"
            aria-expanded
            aria-controls={id}
            aria-activedescendant={activeId}
            aria-label="Search or jump to"
            placeholder="Search or jump to"
            className="h-full w-full bg-transparent text-read outline-none"
            value={q}
            onChange={(event) => {
              setQ(event.currentTarget.value);
              setAt(0);
            }}
            onKeyDown={onKeyDown}
          />
        </div>
        <div
          id={id}
          role="listbox"
          aria-label="Results"
          tabIndex={-1}
          className="scroll-quiet relative max-h-[min(380px,50dvh)] overflow-y-auto p-1.5"
        >
          {groups.map(([group, list]) => (
            // biome-ignore lint/a11y/useSemanticElements: a listbox takes groups, not a fieldset
            <div key={group} role="group" aria-label={group}>
              <div aria-hidden className="px-2.5 pt-2 pb-1 text-faint text-sm">
                {group}
              </div>
              {list.map((command) => (
                // biome-ignore lint/a11y/useKeyWithClickEvents: the field above takes the keys
                <div
                  key={command.id}
                  id={optionId(command)}
                  role="option"
                  tabIndex={-1}
                  aria-selected={command === found[active]}
                  className={cx(
                    "flex min-h-9 items-center gap-3 rounded-md px-2.5",
                    command === found[active] && "bg-hover",
                  )}
                  onPointerMove={() => setAt(found.indexOf(command))}
                  onClick={() => choose(command)}
                >
                  <span className="text-muted">{command.icon}</span>
                  <span className="min-w-0 flex-1 truncate">{command.label}</span>
                  {command.keys ? <Kbd keys={command.keys} /> : null}
                </div>
              ))}
            </div>
          ))}
          <p
            role="status"
            className={found.length ? "sr-only" : "px-2.5 py-8 text-center text-muted"}
          >
            {found.length ? "" : "Nothing found."}
          </p>
        </div>
      </Dialog.Popup>
    </Dialog.Root>
  );
}
