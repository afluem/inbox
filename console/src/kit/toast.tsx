import { Toast as Base } from "@base-ui/react/toast";
import {
  type ComponentType,
  createContext,
  type ReactNode,
  useContext,
  useEffect,
  useRef,
  useState,
} from "react";

type Kind = "ok" | "fail";

interface Said {
  kind: Kind;
  title: string;
  description?: string;
}

type Manager = ReturnType<typeof Base.createToastManager>;

const Context = createContext<(said: Said) => void>(() => undefined);

/**
 * Holds what actions say. What draws it comes after the first page is on
 * screen, and what is said before that waits for it.
 */
export function ToastProvider({ children }: { children: ReactNode }) {
  const [manager] = useState(Base.createToastManager);
  const [View, setView] = useState<ComponentType<{ manager: Manager; onReady: () => void }>>();
  const waiting = useRef<Said[] | undefined>([]);
  const say = useRef((said: Said) => {
    if (waiting.current) waiting.current.push(said);
    else
      manager.add({
        title: said.title,
        description: said.description,
        type: said.kind,
        priority: said.kind === "fail" ? "high" : "low",
        timeout: said.kind === "fail" ? 0 : undefined,
      });
  }).current;
  useEffect(() => {
    let here = true;
    void import("./toasts.tsx").then((m) => here && setView(() => m.Toasts));
    return () => {
      here = false;
    };
  }, []);
  return (
    <Context value={say}>
      {children}
      {View ? (
        <View
          manager={manager}
          onReady={() => {
            const said = waiting.current ?? [];
            waiting.current = undefined;
            said.forEach(say);
          }}
        />
      ) : null}
    </Context>
  );
}

/** Says what an action did. What failed stays until a person dismisses it; the rest leaves by itself. */
export function useToast() {
  return { add: useContext(Context) };
}
