import { Check, ChevronDown } from "lucide-react";
import { type ComponentProps, createContext, type ReactNode, useContext, useId } from "react";
import { cx } from "./cx.ts";

interface FieldParts {
  id: string;
  describedBy: string | undefined;
}

const FieldContext = createContext<FieldParts | null>(null);

const useField = () => useContext(FieldContext);

const LABEL = "font-medium text-ink text-sm";

/** A label above, one control, and one line of help below. */
export function Field({
  label,
  help,
  children,
}: {
  label: ReactNode;
  help?: ReactNode;
  children: ReactNode;
}) {
  const id = useId();
  const describedBy = help ? `${id}-help` : undefined;
  return (
    <div className="flex flex-col gap-1.5">
      <label className={LABEL} htmlFor={id}>
        {label}
      </label>
      <FieldContext.Provider value={{ id, describedBy }}>{children}</FieldContext.Provider>
      {help ? (
        <span className="text-muted text-sm" id={describedBy}>
          {help}
        </span>
      ) : null}
    </div>
  );
}

const BOX =
  "flex w-full min-w-0 items-center rounded-md border border-control bg-surface transition-colors duration-100 focus-within:border-focus focus-within:outline-1 focus-within:outline-focus";

const INNER =
  "w-full min-w-0 bg-transparent text-ink outline-none pointer-coarse:text-[16px] disabled:opacity-60";

/** A text field. Inside a `Field` it takes its label and its help from it. */
export function Input({
  mono,
  suffix,
  className,
  ...rest
}: ComponentProps<"input"> & { mono?: boolean; suffix?: ReactNode }) {
  const field = useField();
  return (
    <span className={cx(BOX, "h-9 pointer-coarse:h-11", className)}>
      <input
        id={field?.id}
        aria-describedby={field?.describedBy}
        className={cx(INNER, "h-full px-3", mono && "font-mono text-sm")}
        {...rest}
      />
      {suffix ? <span className="shrink-0 pr-3 text-muted text-sm">{suffix}</span> : null}
    </span>
  );
}

/** A text of several lines, which grows with it. */
export function Textarea({
  mono,
  tall,
  ...rest
}: ComponentProps<"textarea"> & { mono?: boolean; tall?: boolean }) {
  const field = useField();
  return (
    <span className={BOX}>
      <textarea
        id={field?.id}
        aria-describedby={field?.describedBy}
        className={cx(
          INNER,
          "field-sizing-content block resize-none px-3 py-2",
          tall ? "min-h-48" : "min-h-20",
          mono && "font-mono text-sm",
        )}
        {...rest}
      />
    </span>
  );
}

/** The platform's own list, on every device. */
export function Select({ children, ...rest }: ComponentProps<"select">) {
  const field = useField();
  return (
    <span className={cx(BOX, "relative h-9 pointer-coarse:h-11")}>
      <select
        id={field?.id}
        aria-describedby={field?.describedBy}
        className={cx(INNER, "h-full appearance-none truncate rounded-md pr-9 pl-3")}
        {...rest}
      >
        {children}
      </select>
      <ChevronDown
        size={15}
        aria-hidden
        className="pointer-events-none absolute right-3 text-muted"
      />
    </span>
  );
}

const Hint = ({ children }: { children?: ReactNode }) =>
  children ? <span className="block text-muted text-sm">{children}</span> : null;

/** A choice that waits for the button of its form. */
export function Checkbox({
  label,
  hint,
  ...rest
}: Omit<ComponentProps<"input">, "type"> & { label: ReactNode; hint?: ReactNode }) {
  return (
    <label className="flex min-w-0 items-start gap-2.5 py-1 pointer-coarse:py-2">
      <span className="relative mt-0.5 grid size-4 shrink-0 place-items-center">
        <input
          type="checkbox"
          className="peer absolute inset-0 appearance-none rounded-[4px] border border-control bg-surface transition-colors duration-100 checked:border-primary checked:bg-primary"
          {...rest}
        />
        <Check
          size={12}
          strokeWidth={3}
          aria-hidden
          className="pointer-events-none relative text-on-primary opacity-0 peer-checked:opacity-100"
        />
      </span>
      <span className="min-w-0 [overflow-wrap:anywhere]">
        {label}
        <Hint>{hint}</Hint>
      </span>
    </label>
  );
}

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
      <legend className={cx(LABEL, "mb-1.5")}>{label}</legend>
      <div className="divide-y divide-line overflow-hidden rounded-lg border border-line-strong bg-surface">
        {options.map((option) => (
          <label
            key={option.value}
            className="flex items-start gap-3 px-3.5 py-2.5 transition-colors duration-100 has-focus-visible:outline-2 has-focus-visible:outline-focus has-focus-visible:-outline-offset-2 hover:bg-sunken has-checked:bg-sunken has-disabled:cursor-default has-disabled:opacity-50"
          >
            <input
              type="radio"
              name={name}
              value={option.value}
              checked={option.value === value}
              disabled={option.disabled}
              onChange={() => onValueChange(option.value)}
              className="mt-0.5 size-4 shrink-0 appearance-none rounded-full border border-control bg-surface outline-none transition-[border-width] duration-100 checked:border-[5px] checked:border-primary"
            />
            <span className="min-w-0">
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
    <fieldset className="flex w-fit gap-0.5 rounded-md bg-hover p-0.5" aria-label={label}>
      {options.map((option) => (
        <label
          key={option.value}
          className="flex h-6 items-center rounded-sm px-2.5 font-medium text-muted text-sm transition-[color,background-color,box-shadow] duration-150 has-checked:bg-raised has-checked:text-ink has-checked:shadow-control has-focus-visible:outline-2 has-focus-visible:outline-focus hover:text-ink pointer-coarse:h-9"
        >
          <input
            type="radio"
            className="sr-only"
            name={name}
            checked={option.value === value}
            onChange={() => onValueChange(option.value)}
          />
          {option.label}
        </label>
      ))}
    </fieldset>
  );
}

/** How the fields of a form stack. */
export const FORM = "flex flex-col gap-5";
