import { Check, ChevronDown, CircleAlert } from "lucide-react";
import {
  type ComponentProps,
  createContext,
  type ReactNode,
  useContext,
  useEffect,
  useId,
} from "react";
import { cx } from "./cx.ts";

interface FieldParts {
  id: string;
  describedBy: string | undefined;
  invalid: boolean;
}

const FieldContext = createContext<FieldParts | null>(null);

const useField = () => useContext(FieldContext);

const LABEL = "font-medium text-ink text-sm";

/**
 * A label above, one control, and one line below: what is wrong with the
 * value, or else the help. An error moves the focus to the control.
 */
export function Field({
  label,
  help,
  error,
  optional,
  className,
  children,
}: {
  label: ReactNode;
  help?: ReactNode;
  /** What is wrong with the value; it takes the place of the help. */
  error?: ReactNode;
  /** Says beside the label that the field may stay empty. */
  optional?: boolean;
  className?: string;
  children: ReactNode;
}) {
  const id = useId();
  const describedBy = help || error ? `${id}-note` : undefined;
  const wrong = Boolean(error);
  useEffect(() => {
    if (wrong) document.getElementById(id)?.focus();
  }, [wrong, id]);
  return (
    <div className={cx("flex min-w-0 flex-col gap-1.5", className)}>
      <div className="flex items-baseline justify-between gap-3">
        <label className={LABEL} htmlFor={id}>
          {label}
        </label>
        {optional ? <span className="text-faint text-sm">Optional</span> : null}
      </div>
      <FieldContext.Provider value={{ id, describedBy, invalid: Boolean(error) }}>
        {children}
      </FieldContext.Provider>
      {error ? (
        <span className="flex items-start gap-1.5 text-fail text-sm" id={describedBy} role="alert">
          <CircleAlert size={14} aria-hidden className="mt-0.5" />
          <span className="min-w-0 [overflow-wrap:anywhere]">{error}</span>
        </span>
      ) : help ? (
        <span className="text-muted text-sm [overflow-wrap:anywhere]" id={describedBy}>
          {help}
        </span>
      ) : null}
    </div>
  );
}

const BOX =
  "flex w-full min-w-0 items-center rounded-md border border-control bg-surface shadow-control transition-[border-color,box-shadow,background-color] duration-100 focus-within:border-focus focus-within:ring-3 focus-within:ring-focus-wash has-disabled:border-line-strong has-disabled:bg-sunken has-disabled:shadow-none has-[[readonly]]:border-line-strong has-[[readonly]]:bg-sunken has-[[readonly]]:shadow-none has-[:user-invalid]:border-fail has-[[aria-invalid=true]]:border-fail has-[:user-invalid]:focus-within:ring-fail-line has-[[aria-invalid=true]]:focus-within:ring-fail-line";

const INNER =
  "w-full min-w-0 bg-transparent text-ink outline-none pointer-coarse:text-[16px] disabled:cursor-default disabled:text-muted";

const HEIGHT = "h-8 pointer-coarse:h-11";

/** A text field. Inside a `Field` it takes its label and its help from it. */
export function Input({
  mono,
  suffix,
  className,
  ...rest
}: ComponentProps<"input"> & { mono?: boolean; suffix?: ReactNode }) {
  const field = useField();
  return (
    <span className={cx(BOX, HEIGHT, className)}>
      <input
        id={field?.id}
        aria-describedby={field?.describedBy}
        aria-invalid={field?.invalid || undefined}
        className={cx(INNER, "h-full px-3", mono && "font-mono text-sm")}
        {...rest}
      />
      {suffix ? (
        <span className="max-w-[60%] shrink-0 truncate pr-3 text-muted text-sm">{suffix}</span>
      ) : null}
    </span>
  );
}

/** A text of several lines, which grows with it. */
export function Textarea({
  mono,
  tall,
  className,
  ...rest
}: ComponentProps<"textarea"> & { mono?: boolean; tall?: boolean }) {
  const field = useField();
  return (
    <span className={cx(BOX, className)}>
      <textarea
        id={field?.id}
        aria-describedby={field?.describedBy}
        aria-invalid={field?.invalid || undefined}
        className={cx(
          INNER,
          "field-sizing-content block resize-none px-3 py-1.5",
          tall ? "min-h-48" : "min-h-20",
          mono && "font-mono text-sm leading-5",
        )}
        {...rest}
      />
    </span>
  );
}

/** The platform's own list, on every device. */
export function Select({ children, className, ...rest }: ComponentProps<"select">) {
  const field = useField();
  return (
    <span className={cx(BOX, HEIGHT, "relative", className)}>
      <select
        id={field?.id}
        aria-describedby={field?.describedBy}
        aria-invalid={field?.invalid || undefined}
        className={cx(INNER, "h-full appearance-none truncate rounded-md pr-8 pl-3")}
        {...rest}
      >
        {children}
      </select>
      <ChevronDown
        size={15}
        aria-hidden
        className="pointer-events-none absolute right-2.5 text-muted"
      />
    </span>
  );
}

const Hint = ({ children }: { children?: ReactNode }) =>
  children ? <span className="block font-normal text-muted text-sm">{children}</span> : null;

/** A choice that waits for the button of its form. */
export function Checkbox({
  label,
  hint,
  ...rest
}: Omit<ComponentProps<"input">, "type"> & { label: ReactNode; hint?: ReactNode }) {
  return (
    <label className="group flex min-h-7 min-w-0 items-start gap-2.5 py-1 has-disabled:cursor-default has-disabled:opacity-50 pointer-coarse:min-h-11 pointer-coarse:py-3">
      <span className="relative mt-0.5 grid size-4 shrink-0 place-items-center">
        <input
          type="checkbox"
          className="peer absolute inset-0 appearance-none rounded-[4px] border border-control bg-surface shadow-control transition-colors duration-100 checked:border-primary checked:bg-primary group-hover:not-checked:not-disabled:border-ink"
          {...rest}
        />
        <Check
          size={12}
          strokeWidth={3}
          aria-hidden
          className="pointer-events-none relative scale-75 text-on-primary opacity-0 transition-[opacity,scale] duration-100 peer-checked:scale-100 peer-checked:opacity-100 motion-reduce:transition-none"
        />
      </span>
      <span className="min-w-0 [overflow-wrap:anywhere]">
        {label}
        <Hint>{hint}</Hint>
      </span>
    </label>
  );
}

/** The name of a group of choices, which looks like the label of a field. */
export const Legend = ({ children }: { children: ReactNode }) => (
  <legend className={cx(LABEL, "mb-1.5")}>{children}</legend>
);

export interface RadioOption<Value extends string> {
  value: Value;
  label: ReactNode;
  hint?: ReactNode;
  disabled?: boolean;
}

/** One answer out of a few, each with room for a line that explains it. */
export function RadioGroup<Value extends string>({
  label,
  value,
  onValueChange,
  options,
}: {
  label: ReactNode;
  value: Value;
  onValueChange: (value: Value) => void;
  options: RadioOption<Value>[];
}) {
  const name = useId();
  return (
    <fieldset className="min-w-0">
      <Legend>{label}</Legend>
      <div className="divide-y divide-line overflow-hidden rounded-lg border border-line-strong bg-surface shadow-control">
        {options.map((option) => (
          <label
            key={option.value}
            className="group flex items-start gap-3 px-3.5 py-2.5 transition-colors duration-100 has-focus-visible:outline-2 has-focus-visible:outline-focus has-focus-visible:-outline-offset-2 hover:bg-sunken has-checked:bg-sunken has-disabled:cursor-default has-disabled:opacity-50 has-disabled:hover:bg-transparent pointer-coarse:py-3"
          >
            <input
              type="radio"
              name={name}
              value={option.value}
              checked={option.value === value}
              disabled={option.disabled}
              onChange={() => onValueChange(option.value)}
              className="mt-0.5 size-4 shrink-0 appearance-none rounded-full border border-control bg-surface outline-none transition-[border-width,border-color] duration-100 checked:border-[5px] checked:border-primary group-hover:not-checked:not-disabled:border-ink"
            />
            <span className="min-w-0 [overflow-wrap:anywhere]">
              <span className="font-medium">{option.label}</span>
              <Hint>{option.hint}</Hint>
            </span>
          </label>
        ))}
      </div>
    </fieldset>
  );
}

/** Two or three views of the same thing, side by side. */
export function Segmented<Value extends string>({
  label,
  value,
  onValueChange,
  options,
}: {
  label: string;
  value: Value;
  onValueChange: (value: Value) => void;
  options: { value: Value; label: string }[];
}) {
  const name = useId();
  return (
    <fieldset
      className="flex w-fit max-w-full gap-0.5 rounded-md bg-hover p-0.5"
      aria-label={label}
    >
      {options.map((option) => (
        <label
          key={option.value}
          className="flex h-7 min-w-0 items-center rounded-sm px-2.5 font-medium text-muted text-sm transition-[color,background-color,box-shadow] duration-150 has-checked:bg-raised has-checked:text-ink has-checked:shadow-control has-focus-visible:outline-2 has-focus-visible:outline-focus hover:text-ink pointer-coarse:h-10"
        >
          <input
            type="radio"
            className="sr-only"
            name={name}
            checked={option.value === value}
            onChange={() => onValueChange(option.value)}
          />
          <span className="truncate">{option.label}</span>
        </label>
      ))}
    </fieldset>
  );
}

/** How the fields of a form stack. */
export const FORM = "flex flex-col gap-5";
