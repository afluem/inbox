import { QueryClientProvider } from "@tanstack/react-query";
import { RouterProvider } from "@tanstack/react-router";
import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import {
  applyTheme,
  readTheme,
  ShortcutsProvider,
  ToastProvider,
  TooltipProvider,
} from "./kit/index.ts";
import { createQueryClient } from "./queries.ts";
import { router } from "./router.tsx";
import "./kit/theme.css";

applyTheme(readTheme());

const isSkippedTransition = (reason: unknown) =>
  reason instanceof DOMException &&
  reason.name === "AbortError" &&
  reason.message.includes("Transition was skipped");
window.addEventListener("unhandledrejection", (event) => {
  if (isSkippedTransition(event.reason)) event.preventDefault();
});

const queryClient = createQueryClient();
const root = document.getElementById("root");
if (!root) throw new Error("index.html has no #root element");

createRoot(root).render(
  <StrictMode>
    <QueryClientProvider client={queryClient}>
      <ShortcutsProvider>
        <TooltipProvider>
          <ToastProvider>
            <RouterProvider router={router} />
          </ToastProvider>
        </TooltipProvider>
      </ShortcutsProvider>
    </QueryClientProvider>
  </StrictMode>,
);
