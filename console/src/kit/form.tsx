import { Check, ChevronDown, CircleAlert } from "lucide-react";
import {
  type ComponentProps,
  createContext,
  type FormEvent,
  type ReactNode,
  type RefObject,
  useContext,
  useEffect,
  useId,
  useRef,
  useState,
} from "react";
import { cx } from "./cx.ts";
import { Hint } from "./hint.tsx";

interface FieldParts {
  id: string;
  describedBy: string | undefined;
  invalid: boolean;
}

const FieldContext = createContext<FieldParts | null>(null);

const useField = () => useContext(FieldContext);

const LABEL = "font-medium text-ink text-sm";

type Control = HTMLInputElement | HTMLTextAreaElement | HTMLSelectElement;

const isControl = (target: EventTarget | null): target is Control =>
  target instanceof HTMLInputElement ||
  target instanceof HTMLTextAreaElement ||
  target instanceof HTMLSelectElement;

const count = (value: string) => Number(value).toLocaleString("en-US");

/** What is wrong with the value of a control, in the words of the console; undefined while it is fine. */
export function faultOf(control: Control): string | undefined {
  const { validity } = control;
  if (validity.valid) return undefined;
  if (validity.valueMissing) return "Fill this in.";
  if (validity.badInput) return "Use a number.";
  if (validity.typeMismatch)
    return control.type === "email"
      ? "Use an email address."
      : "Use a whole address, such as https://example.com.";
  if (validity.tooShort) return `Use ${control.getAttribute("minlength")} characters or more.`;
  if (validity.tooLong) return `Use ${control.getAttribute("maxlength")} characters or fewer.`;
  if (validity.patternMismatch) {
    const format = control.dataset.format ?? "";
    return format
      ? `Use ${format.charAt(0).toLowerCase()}${format.slice(1)}.`
      : "Use another value.";
  }
  if (validity.rangeUnderflow || validity.rangeOverflow) {
    const [min, max] = [control.getAttribute("min"), control.getAttribute("max")];
    const unit = control.dataset.unit ? ` ${control.dataset.unit}` : "";
    if (min !== null && max !== null) return `Use ${count(min)} to ${count(max)}${unit}.`;
    return min !== null ? `Use ${count(min)} or more.` : `Use ${count(max ?? "0")} or fewer.`;
  }
  if (validity.stepMismatch) return "Use a whole number.";
  return "Use another value.";
}

/**
 * A form that checks its fields itself, so that what is wrong shows under the
 * field in the words of the console and not in a bubble of the browser. It
 * calls `onSubmit` when every field is fine, and else moves the focus to the
 * first that is not.
 */
export function Form({
  onSubmit,
  ...rest
}: Omit<ComponentProps<"form">, "onSubmit" | "noValidate"> & { onSubmit: () => void }) {
  const submit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    event.stopPropagation();
    const form = event.currentTarget;
    const wrong = [...form.elements].find(
      (control): control is Control => isControl(control) && !control.validity.valid,
    );
    if (!wrong) return onSubmit();
    form.checkValidity();
    wrong.focus();
    wrong.scrollIntoView({ block: "nearest" });
  };
  return <form noValidate onSubmit={submit} {...rest} />;
}

/** What the controls inside an element lack since the form was sent; `said` is what it says then. */
function useMissing(within: RefObject<HTMLElement | null>, said: string) {
  const [missing, setMissing] = useState(false);
  useEffect(() => {
    const element = within.current;
    if (!element) return;
    const onInvalid = () => setMissing(true);
    const onChange = () => setMissing(false);
    element.addEventListener("invalid", onInvalid, true);
    element.addEventListener("change", onChange);
    return () => {
      element.removeEventListener("invalid", onInvalid, true);
      element.removeEventListener("change", onChange);
    };
  }, [within]);
  return missing ? said : undefined;
}

/** The line under a field or a group that says what is wrong with it. */
export const Fault = ({ id, children }: { id?: string; children: ReactNode }) => (
  <span className="flex items-start gap-1.5 text-fail text-sm" id={id} role="alert">
    <CircleAlert size={14} aria-hidden className="mt-0.5" />
    <span className="min-w-0 [overflow-wrap:anywhere]">{children}</span>
  </span>
);

/** What a group of controls or one of them is called, and what explains it to who asks. */
const Label = ({
  help,
  about,
  children,
}: {
  help?: ReactNode;
  about: string;
  children: ReactNode;
}) => (
  <span className="flex min-w-0 items-center gap-1.5">
    {children}
    {help ? (
      <Hint about={about} described>
        {help}
      </Hint>
    ) : null}
  </span>
);

/**
 * What the control inside an element does not take, in the words of the
 * console: checked when its form is sent and when a person leaves the control,
 * and undefined while the value is fine. A `Field` shows it by itself; a
 * control with a layout of its own shows it in a `Fault`. It hears what a
 * person types at the document, after React has taken the value: heard
 * earlier, the fault would draw the control again with the value from before,
 * and the key would be lost.
 */
export function useFault<Box extends HTMLElement>() {
  const [element, box] = useState<Box | null>(null);
  const [fault, setFault] = useState<string>();
  useEffect(() => {
    if (!element) return;
    const onInvalid = ({ target }: Event) => {
      if (isControl(target)) setFault(faultOf(target));
    };
    const onLeave = (event: Event) => {
      const { target } = event;
      const pressed =
        event instanceof FocusEvent && event.relatedTarget instanceof HTMLButtonElement;
      if (isControl(target) && !pressed && !target.validity.valueMissing) setFault(faultOf(target));
    };
    const onInput = ({ target }: Event) => {
      if (isControl(target) && element.contains(target))
        setFault((said) => (said ? faultOf(target) : said));
    };
    element.addEventListener("invalid", onInvalid, true);
    element.addEventListener("focusout", onLeave);
    document.addEventListener("input", onInput);
    return () => {
      element.removeEventListener("invalid", onInvalid, true);
      element.removeEventListener("focusout", onLeave);
      document.removeEventListener("input", onInput);
    };
  }, [element]);
  return [box, fault] as const;
}

/**
 * A label above one control. A line below it says what is wrong with the
 * value, and nothing else: what the instance refused, or what the control
 * itself does not take, checked when the form is sent and when a person leaves
 * the control. An error of the instance moves the focus to the control.
 */
export function Field({
  label: name,
  optional,
  help,
  aside,
  error: refused,
  className,
  children,
}: {
  label: string;
  /** Says so in the label, since most fields are needed. */
  optional?: boolean;
  /** What a person may want to know about the field, beside its label. */
  help?: ReactNode;
  /** What a person does for the field elsewhere, such as making the key it asks for. */
  aside?: ReactNode;
  /** What is wrong with the value. */
  error?: ReactNode;
  className?: string;
  children: ReactNode;
}) {
  const id = useId();
  const [box, fault] = useFault<HTMLDivElement>();
  const label = optional ? `${name} (optional)` : name;
  const error = refused ?? fault;
  const describedBy = help || error ? `${id}-note` : undefined;
  const wrong = Boolean(refused);
  useEffect(() => {
    if (!wrong) return;
    const control = document.getElementById(id);
    control?.focus();
    control?.scrollIntoView({ block: "center" });
  }, [wrong, id]);
  return (
    <div ref={box} className={cx("flex min-w-0 flex-col gap-1.5", className)}>
      <div className="flex items-baseline justify-between gap-3">
        <Label help={help} about={name}>
          <label className={LABEL} htmlFor={id}>
            {label}
          </label>
        </Label>
        {aside ? <span className="text-sm">{aside}</span> : null}
      </div>
      <FieldContext.Provider value={{ id, describedBy, invalid: Boolean(error) }}>
        {children}
      </FieldContext.Provider>
      {error ? (
        <Fault id={describedBy}>{error}</Fault>
      ) : help ? (
        <span id={describedBy} hidden>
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
  format,
  className,
  ...rest
}: ComponentProps<"input"> & {
  mono?: boolean;
  suffix?: ReactNode;
  /** What its `pattern` takes, as the field says it when a value is something else: "Letters and digits". */
  format?: string;
}) {
  const field = useField();
  return (
    <span className={cx(BOX, HEIGHT, className)}>
      <input
        id={field?.id}
        aria-describedby={field?.describedBy}
        aria-invalid={field?.invalid || undefined}
        data-format={format}
        data-unit={typeof suffix === "string" ? suffix : undefined}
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
          "scroll-quiet field-sizing-content block max-h-60 resize-none overflow-y-auto px-3 py-1.5",
          tall ? "min-h-48" : "min-h-16",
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

const CHOICE =
  "group flex min-h-7 min-w-0 items-start gap-2.5 py-1 has-disabled:cursor-default has-disabled:text-muted pointer-coarse:min-h-11 pointer-coarse:py-3";

/** A choice that waits for the button of its form. */
export function Checkbox({
  label,
  hint,
  ...rest
}: Omit<ComponentProps<"input">, "type"> & { label: string; hint?: ReactNode }) {
  const id = useId();
  const choice = (
    <label className={CHOICE}>
      <span className="relative mt-0.5 grid size-4 shrink-0 place-items-center">
        <input
          type="checkbox"
          aria-describedby={hint ? id : undefined}
          className="peer absolute inset-0 appearance-none rounded-[4px] border border-control bg-surface shadow-control transition-colors duration-100 checked:border-primary checked:bg-primary disabled:opacity-50 group-hover:not-checked:not-disabled:border-ink"
          {...rest}
        />
        <Check
          size={12}
          strokeWidth={3}
          aria-hidden
          className="pointer-events-none relative scale-75 text-on-primary opacity-0 transition-[opacity,scale] duration-100 peer-checked:scale-100 peer-checked:opacity-100 motion-reduce:transition-none"
        />
      </span>
      <span className="min-w-0 [overflow-wrap:anywhere]">{label}</span>
    </label>
  );
  if (!hint) return choice;
  return (
    <div className="flex min-w-0 items-start gap-1.5">
      {choice}
      <span className="flex h-7 items-center pointer-coarse:h-11">
        <Hint about={label} described>
          {hint}
        </Hint>
      </span>
      <span id={id} hidden>
        {hint}
      </span>
    </div>
  );
}

/** Choices under one name, which looks like the label of a field. */
export function Choices({
  label,
  help,
  missing: said = "Choose one.",
  wide,
  children,
}: {
  label: string;
  help?: ReactNode;
  /** What it says when the form is sent while a choice it needs is not made. */
  missing?: string;
  /** Two beside each other where there is room, for many short ones. */
  wide?: boolean;
  children: ReactNode;
}) {
  const id = useId();
  const group = useRef<HTMLFieldSetElement>(null);
  const missing = useMissing(group, said);
  return (
    <fieldset
      ref={group}
      aria-labelledby={id}
      aria-describedby={help || missing ? `${id}-note` : undefined}
      className="flex min-w-0 flex-col"
    >
      <Label help={help} about={label}>
        <span id={id} className={LABEL}>
          {label}
        </span>
      </Label>
      <div className={cx("pt-1", wide && "grid gap-x-5 sm:grid-cols-2")}>{children}</div>
      {missing ? (
        <Fault id={`${id}-note`}>{missing}</Fault>
      ) : help ? (
        <span id={`${id}-note`} hidden>
          {help}
        </span>
      ) : null}
    </fieldset>
  );
}

/** Checkboxes of which a form needs one, outside of `Choices`: the line that says so when none is ticked. */
export function Missing({
  within,
  children,
}: {
  within: RefObject<HTMLElement | null>;
  children: string;
}) {
  const missing = useMissing(within, children);
  return missing ? <Fault>{missing}</Fault> : null;
}

export interface RadioOption<Value extends string> {
  value: Value;
  label: string;
  /** What it does, among the others beside the name of the group. */
  hint?: string;
  disabled?: boolean;
}

/** One answer out of a few. What each does stands together, beside the name of the group. */
export function RadioGroup<Value extends string>({
  label,
  value,
  onValueChange,
  options,
}: {
  label: string;
  value: Value;
  onValueChange: (value: Value) => void;
  options: RadioOption<Value>[];
}) {
  const name = useId();
  const explained = options.filter((option) => option.hint);
  return (
    <Choices
      label={label}
      help={
        explained.length ? (
          <dl className="flex flex-col gap-2">
            {explained.map((option) => (
              <div key={option.value}>
                <dt className="font-medium">{option.label}</dt>
                <dd className="text-muted">{option.hint}</dd>
              </div>
            ))}
          </dl>
        ) : undefined
      }
    >
      {options.map((option) => (
        <label key={option.value} className={CHOICE}>
          <input
            type="radio"
            name={name}
            value={option.value}
            checked={option.value === value}
            disabled={option.disabled}
            aria-describedby={option.hint ? `${name}-${option.value}` : undefined}
            onChange={() => onValueChange(option.value)}
            className="mt-0.5 size-4 shrink-0 appearance-none rounded-full border border-control bg-surface shadow-control transition-[border-width,border-color] duration-100 checked:border-[5px] checked:border-primary disabled:opacity-50 group-hover:not-checked:not-disabled:border-ink motion-reduce:transition-none"
          />
          <span className="min-w-0 [overflow-wrap:anywhere]">{option.label}</span>
          {option.hint ? (
            <span id={`${name}-${option.value}`} hidden>
              {option.hint}
            </span>
          ) : null}
        </label>
      ))}
    </Choices>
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
