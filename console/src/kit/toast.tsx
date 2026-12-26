import { Toast as Base } from "@base-ui/react/toast";
import { X } from "lucide-react";
import type { ReactNode } from "react";
import { Button } from "./button.tsx";
import { StatusIcon } from "./status.tsx";

type Kind = "ok" | "fail";

function List() {
  return Base.useToastManager().toasts.map((toast) => (
    <Base.Root
      key={toast.id}
      toast={toast}
      className="flex w-full items-start gap-2.5 rounded-lg bg-raised py-2.5 pr-1.5 pl-3 text-ink shadow-raised transition-[opacity,translate] duration-150 data-starting-style:translate-y-1.5 data-ending-style:opacity-0 data-starting-style:opacity-0 motion-reduce:transition-none"
    >
      <StatusIcon status={(toast.type as Kind | undefined) ?? "ok"} className="mt-[3px]" />
      <div className="min-w-0 flex-1 pt-px [overflow-wrap:anywhere]">
        <Base.Title className="font-medium" />
        <Base.Description className="text-muted text-sm" />
      </div>
      <Base.Close render={<Button size="sm" variant="ghost" iconOnly aria-label="Dismiss" />}>
        <X size={14} aria-hidden />
      </Base.Close>
    </Base.Root>
  ));
}

export function ToastProvider({ children }: { children: ReactNode }) {
  return (
    <Base.Provider timeout={6000} limit={3}>
      {children}
      <Base.Portal>
        <Base.Viewport className="fixed right-4 bottom-4 left-4 z-60 flex flex-col gap-2 sm:left-auto sm:w-[360px]">
          <List />
        </Base.Viewport>
      </Base.Portal>
    </Base.Provider>
  );
}

/** Says what an action did. What failed stays until a person dismisses it; the rest leaves by itself. */
export function useToast() {
  const manager = Base.useToastManager();
  return {
    add: ({ kind, ...toast }: { kind: Kind; title: string; description?: string }) =>
      manager.add({
        ...toast,
        type: kind,
        priority: kind === "fail" ? "high" : "low",
        timeout: kind === "fail" ? 0 : undefined,
      }),
  };
}
