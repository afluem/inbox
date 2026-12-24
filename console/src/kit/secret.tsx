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
  spare,
  children,
}: {
  open: boolean;
  onClose: () => void;
  title: string;
  secret: string;
  /** What the value is, in one word. */
  noun?: string;
  /** Closing without a copy asks nothing, since the value also went elsewhere. */
  spare?: boolean;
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
        <Dialog.Header>
          <Dialog.Title>{title}</Dialog.Title>
          <Dialog.Description>
            {spare
              ? `The ${noun} is not shown again.`
              : `Copy the ${noun} now. It is not shown again.`}
          </Dialog.Description>
        </Dialog.Header>
        <Dialog.Body>
          <div className="flex items-center gap-2 rounded-lg border border-line-strong bg-sunken py-1 pr-1 pl-3.5">
            <code className="min-w-0 flex-1 py-1 font-mono text-sm leading-5 [overflow-wrap:anywhere]">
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
              <span className="mr-auto font-medium" role="alert">
                {`Close without the ${noun}?`}
              </span>
              <Button onClick={() => setAsking(false)}>Go back</Button>
              <Button variant="danger" onClick={onClose}>
                Close anyway
              </Button>
            </>
          ) : (
            <Button
              variant="primary"
              onClick={() => (copied || spare ? onClose() : setAsking(true))}
            >
              Done
            </Button>
          )}
        </Dialog.Footer>
      </Dialog.Popup>
    </Dialog.Root>
  );
}
