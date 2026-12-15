import type { ComponentProps, ReactNode } from "react";
import { useFieldControl } from "./Field";

// The controls of a form: Input, Select, Textarea, Checkbox and Radio. A page
// never writes <input>, <select>, <textarea> or a <label> around a control
// (guard.test.ts). Inside a Field the control takes its id, its description
// (the hint and the error) and its required and invalid state from the Field;
// outside one it is a plain control, named by `aria-label`.
//
// Look: the V4 classes .form-input and .form-select (styles.css). A control that
// is not full width says so with `width` (auto: as wide as its content; narrow:
// at most 16rem) and one in a dense row with `compact`; `mono` is for a code,
// a path, a URL.
interface Look {
  mono?: boolean;
  compact?: boolean;
  width?: "auto" | "narrow";
}

function look(base: string, { mono, compact, width }: Look, className?: string): string {
  return [base, mono ? "mono" : "", compact ? "form-compact" : "", width ? `form-w-${width}` : "", className ?? ""].filter(Boolean).join(" ");
}

// useWired merges what a Field gives a control into the control's own props.
function useWired(props: { id?: string; required?: boolean; "aria-describedby"?: string; "aria-invalid"?: boolean | "true" | "false" | "grammar" | "spelling" }) {
  const field = useFieldControl();
  return {
    id: props.id ?? field?.id,
    required: props.required ?? (field?.required ? true : undefined),
    "aria-describedby": [props["aria-describedby"], field?.describedBy].filter(Boolean).join(" ") || undefined,
    "aria-invalid": props["aria-invalid"] ?? (field?.invalid ? true : undefined),
  };
}

export type InputProps = ComponentProps<"input"> & Look;

// Input is a one-line text control: `type` text (the default), password, url, time, email.
export function Input({ mono, compact, width, className, ...props }: InputProps) {
  const wired = useWired(props);
  return <input {...props} {...wired} className={look("form-input", { mono, compact, width }, className)} />;
}

export interface SelectOption {
  value: string | number;
  label: string | number;
  disabled?: boolean;
  // Other attributes of the <option> (`lang` of a language name, for one).
  attrs?: Omit<ComponentProps<"option">, "value" | "label" | "disabled" | "children">;
}

export type SelectProps = Omit<ComponentProps<"select">, "children"> & Look & { options?: SelectOption[]; children?: ReactNode };

// Select is a list to choose one from. The options are data (`options`, with
// `attrs` for what an <option> needs besides its value and label); `children`
// (an <optgroup>) is for a list the data cannot say.
export function Select({ options, children, mono, compact, width, className, ...props }: SelectProps) {
  const wired = useWired(props);
  return (
    <select {...props} {...wired} className={look("form-select", { mono, compact, width }, className)}>
      {options?.map((o) => (
        <option key={o.value} value={o.value} disabled={o.disabled} {...o.attrs}>
          {o.label}
        </option>
      ))}
      {children}
    </select>
  );
}

export type TextareaProps = ComponentProps<"textarea"> & Look;

// Textarea is a text control of several lines (`rows`).
export function Textarea({ mono, compact, width, className, ...props }: TextareaProps) {
  const wired = useWired(props);
  return <textarea {...props} {...wired} className={look("form-input form-textarea", { mono, compact, width }, className)} />;
}

// How a Checkbox or a Radio is drawn:
//   check   a ticked line (label.check)
//   choice  one option of a list, drawn as a row (label.choice)
//   plain   the bare label; `className` adds the look of a page's own row
type OptionVariant = "check" | "choice" | "plain";

type OptionProps = Omit<ComponentProps<"input">, "type"> & {
  // label is the text of the option: its accessible name, unless `aria-label` is given.
  label: ReactNode;
  variant?: OptionVariant;
  // labelClassName is the class of the label around the control.
  labelClassName?: string;
  // title is shown on hover over the whole option.
  title?: string;
};

function Option({ type, label, variant = "plain", labelClassName, title, ...props }: OptionProps & { type: "checkbox" | "radio" }) {
  const cls = [variant === "plain" ? "" : variant, labelClassName ?? ""].filter(Boolean).join(" ") || undefined;
  return (
    <label className={cls} title={title}>
      <input {...props} type={type} />{" "}
      {label}
    </label>
  );
}

// Checkbox is a tick with its text.
export function Checkbox(props: OptionProps) {
  return <Option {...props} type="checkbox" />;
}

// Radio is one option of a group (give the options of a group the same `name`).
export function Radio(props: OptionProps) {
  return <Option {...props} type="radio" />;
}
