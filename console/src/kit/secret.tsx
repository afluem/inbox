import { type ReactNode, useEffect, useRef, useState } from "react";
import { Button, CopyButton } from "./button.tsx";
import { Dialog } from "./dialog.tsx";

/** A value shown once. Only its button closes it, and asks first when nobody copied the value. */
export function SecretDialog({
  open,
  onClose,
  title,
  secret,
  noun = "key",
  children,
}: {
  open: boolean;
  onClose: () => void;
  title: string;
  secret: string;
  /** What the value is, in one word. */
  noun?: string;
  children?: ReactNode;
}) {
  const [copied, setCopied] = useState(false);
  const [asking, setAsking] = useState(false);
  const copy = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    if (open) return;
    setCopied(false);
    setAsking(false);
  }, [open]);
  return (
    <Dialog.Root
      open={open}
      disablePointerDismissal
      onOpenChange={(next, details) => {
        if (!next) details.cancel();
      }}
    >
      <Dialog.Popup wide initialFocus={copy}>
        <Dialog.Body>
          <Dialog.Title>{title}</Dialog.Title>
          <Dialog.Description>{`Copy the ${noun} now. It is not shown again.`}</Dialog.Description>
          <div className="flex items-center gap-2 rounded-lg border border-line-strong bg-sunken py-1.5 pr-1.5 pl-3.5">
            <code className="min-w-0 flex-1 font-mono text-sm [overflow-wrap:anywhere]">
              {secret}
            </code>
            <CopyButton
              ref={copy}
              value={secret}
              label={`Copy ${noun}`}
              onCopied={() => {
                setCopied(true);
                setAsking(false);
              }}
            />
          </div>
          {children}
        </Dialog.Body>
        <Dialog.Footer>
          {asking ? (
            <>
              <span className="mr-auto text-sm" role="alert">
                {`Close without the ${noun}?`}
              </span>
              <Button onClick={() => setAsking(false)}>Go back</Button>
              <Button variant="danger" onClick={onClose}>
                Close anyway
              </Button>
            </>
          ) : (
            <Button variant="primary" onClick={() => (copied ? onClose() : setAsking(true))}>
              Done
            </Button>
          )}
        </Dialog.Footer>
      </Dialog.Popup>
    </Dialog.Root>
  );
}
