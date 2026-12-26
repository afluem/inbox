import {
  createContext,
  type ReactNode,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
} from "react";
import { Dialog } from "./dialog.tsx";
import { apple, Kbd } from "./kbd.tsx";

export interface Shortcut {
  /** "g h" (one after the other), "c" (one key) or "mod+k" (Command, or Control off Apple). */
  keys: string;
  description: string;
  group?: string;
  run: () => void;
}

interface Registered extends Shortcut {
  id: number;
}

const Context = createContext<{
  register: (shortcut: Shortcut) => () => void;
  openHelp: () => void;
} | null>(null);

const OFF = "inbox.single-keys-off";
const SEQUENCE = 1500;

const typing = (target: EventTarget | null) =>
  target instanceof HTMLElement &&
  (target.isContentEditable || /^(INPUT|TEXTAREA|SELECT)$/.test(target.tagName));

/** Whether a dialog or a menu covers the page, so that a key is not meant for what is under it. A toast covers nothing, and does not count. */
export const covered = () =>
  Boolean(document.querySelector('[role="dialog"]:not([aria-modal="false"]), [role="menu"]'));

/** Runs the shortcuts of what is on screen, and lists them with "?". */
export function ShortcutsProvider({ children }: { children: ReactNode }) {
  const [list, setList] = useState<Registered[]>([]);
  const [help, setHelp] = useState(false);
  const [single, setSingle] = useState(() => localStorage.getItem(OFF) === null);
  const id = useRef(0);
  const state = useRef({ list, single });
  state.current = { list, single };

  const register = useCallback((shortcut: Shortcut) => {
    id.current += 1;
    const entry = { ...shortcut, id: id.current };
    setList((before) => [...before, entry]);
    return () => setList((before) => before.filter((s) => s.id !== entry.id));
  }, []);
  const openHelp = useCallback(() => setHelp(true), []);
  useEffect(
    () => register({ keys: "?", description: "Keyboard shortcuts", run: openHelp }),
    [register, openHelp],
  );

  useEffect(() => {
    let first: string | undefined;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const forget = () => {
      first = undefined;
      clearTimeout(timer);
    };
    const onKeyDown = (event: KeyboardEvent) => {
      if (!event.key || event.repeat || event.isComposing || event.defaultPrevented) return;
      const key = event.key.toLowerCase();
      const find = (keys: string) => state.current.list.findLast((s) => s.keys === keys);
      const run = (shortcut: Shortcut | undefined) => {
        if (!shortcut) return;
        event.preventDefault();
        shortcut.run();
      };
      if (event.metaKey || event.ctrlKey) {
        if (event.altKey || event.shiftKey || (apple() && event.ctrlKey)) return;
        return run(find(`mod+${key}`));
      }
      if (!state.current.single || event.altKey || typing(event.target) || covered())
        return forget();
      if (event.shiftKey && /^[a-z]$/.test(key)) return forget();
      if (first) {
        const both = find(`${first} ${key}`);
        forget();
        return run(both);
      }
      if (state.current.list.some((s) => s.keys.startsWith(`${key} `))) {
        first = key;
        timer = setTimeout(forget, SEQUENCE);
        return;
      }
      run(find(key));
    };
    window.addEventListener("keydown", onKeyDown);
    window.addEventListener("pointerdown", forget);
    return () => {
      forget();
      window.removeEventListener("keydown", onKeyDown);
      window.removeEventListener("pointerdown", forget);
    };
  }, []);

  const value = useMemo(() => ({ register, openHelp }), [register, openHelp]);
  const groups = Map.groupBy(list, (s) => s.group ?? "General");
  return (
    <Context.Provider value={value}>
      {children}
      <Dialog.Root open={help} onOpenChange={setHelp}>
        <Dialog.Popup focusSelf>
          <Dialog.Body>
            <Dialog.Title>Keyboard shortcuts</Dialog.Title>
            {[...groups].map(([group, shortcuts]) => (
              <section key={group} className="flex flex-col gap-1">
                <h3 className="pb-1 text-faint text-sm">{group}</h3>
                <dl className="flex flex-col">
                  {shortcuts.map((s) => (
                    <div key={s.id} className="flex h-8 items-center justify-between gap-4">
                      <dt>{s.description}</dt>
                      <dd>
                        <span className="sr-only">{s.keys.replace(" ", " then ")}</span>
                        <Kbd keys={s.keys} />
                      </dd>
                    </div>
                  ))}
                </dl>
              </section>
            ))}
          </Dialog.Body>
          <Dialog.Footer>
            <label className="flex flex-1 items-center gap-2 text-muted text-sm">
              <input
                type="checkbox"
                className="size-4 accent-primary"
                checked={single}
                onChange={(event) => {
                  const on = event.currentTarget.checked;
                  setSingle(on);
                  if (on) localStorage.removeItem(OFF);
                  else localStorage.setItem(OFF, "1");
                }}
              />
              Single-key shortcuts
            </label>
          </Dialog.Footer>
        </Dialog.Popup>
      </Dialog.Root>
    </Context.Provider>
  );
}

/** Registers a shortcut while the component is on screen; `undefined` registers none. */
export function useShortcut(shortcut: Shortcut | undefined) {
  const register = useContext(Context)?.register;
  const run = useRef(shortcut?.run);
  run.current = shortcut?.run;
  const { keys, description, group } = shortcut ?? {};
  useEffect(() => {
    if (!register || !keys || !description) return;
    return register({ keys, description, group, run: () => run.current?.() });
  }, [register, keys, description, group]);
}

export const useShortcutsHelp = () => useContext(Context)?.openHelp;
