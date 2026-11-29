import { forwardRef, useId, type InputHTMLAttributes } from "react";
import { cn } from "./cn";

export interface FieldProps extends InputHTMLAttributes<HTMLInputElement> {
  label: string;
  error?: string;
}

/** Labelled text input. */
export const Field = forwardRef<HTMLInputElement, FieldProps>(function Field(
  { label, error, className, id, ...rest },
  ref,
) {
  const generated = useId();
  const inputId = id ?? generated;
  return (
    <div className="flex flex-col gap-1.5">
      <label htmlFor={inputId} className="text-[13px] font-medium text-muted">
        {label}
      </label>
      <input
        ref={ref}
        id={inputId}
        aria-invalid={error ? true : undefined}
        className={cn(
          "h-10 rounded-md border border-line bg-raised px-3 text-sm text-ink",
          "placeholder:text-faint transition-colors",
          "hover:border-line-strong focus:border-accent focus:outline-none focus:ring-3 focus:ring-accent-soft",
          error && "border-danger",
          className,
        )}
        {...rest}
      />
      {error && <p className="text-[13px] text-danger">{error}</p>}
    </div>
  );
});
