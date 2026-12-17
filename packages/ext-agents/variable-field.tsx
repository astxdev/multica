/**
 * @file variable-field.tsx
 * @description Text field with n8n-style autocomplete for flow variables.
 *
 * Responsibility: the suggestion list and its keyboard/mouse interaction. What
 * to suggest and how to insert it is decided in flow-variables.ts. Copy is pt-BR.
 * Layer: web (fork package)
 *
 * @example
 * <VariableField label="Instrução" mode="template" value={text} onChange={setText} variables={vars} problems={[]} />
 */
"use client";

import { useEffect, useId, useRef, useState } from "react";
import { Input } from "@multica/ui/components/ui/input";
import { Textarea } from "@multica/ui/components/ui/textarea";
import {
  applyCompletion,
  filterVariables,
  findCompletion,
  type Completion,
  type FieldMode,
  type FlowVariable,
} from "./flow-variables";

type FieldElement = HTMLInputElement | HTMLTextAreaElement;

/**
 * @param props.mode - "template" opens on `{{` in a textarea; "path" opens on focus in an input
 * @param props.problems - Messages about broken references, shown under the field
 */
export function VariableField(props: {
  label: string;
  mode: FieldMode;
  value: string;
  onChange: (value: string) => void;
  variables: FlowVariable[];
  problems: string[];
  placeholder?: string;
  hint?: string;
}) {
  const { mode, value, variables } = props;
  const ref = useRef<FieldElement | null>(null);
  const listRef = useRef<HTMLDivElement>(null);
  const listId = useId();
  const [completion, setCompletion] = useState<Completion | null>(null);
  const [active, setActive] = useState(0);
  // Caret to restore after an insertion, once React has written the new value.
  const pendingCaret = useRef<number | null>(null);

  useEffect(() => {
    if (pendingCaret.current === null) return;
    ref.current?.setSelectionRange(pendingCaret.current, pendingCaret.current);
    pendingCaret.current = null;
  }, [value]);

  useEffect(() => {
    listRef.current?.querySelector('[aria-selected="true"]')?.scrollIntoView({ block: "nearest" });
  }, [active]);

  // A complete path needs no suggestions; keeping the list closed also lets
  // Enter and Tab behave normally again.
  const exact = mode === "path" && variables.some((v) => v.path === value);
  const options = completion && !exact ? filterVariables(variables, completion.query) : [];
  const open = options.length > 0;

  const sync = (element: FieldElement) => {
    setCompletion(findCompletion(element.value, element.selectionStart ?? element.value.length, mode));
    setActive(0);
  };

  const choose = (variable: FlowVariable) => {
    if (!completion) return;
    const next = applyCompletion(value, completion, variable.path, mode);
    pendingCaret.current = next.caret;
    setCompletion(null);
    props.onChange(next.text);
    ref.current?.focus();
  };

  const onKeyDown = (event: React.KeyboardEvent) => {
    if (!open || event.nativeEvent.isComposing) return;
    switch (event.key) {
      case "ArrowDown":
        setActive((i) => (i + 1) % options.length);
        break;
      case "ArrowUp":
        setActive((i) => (i - 1 + options.length) % options.length);
        break;
      case "Enter":
      case "Tab": {
        if (event.shiftKey) return;
        const option = options[active];
        if (option) choose(option);
        break;
      }
      case "Escape":
        setCompletion(null);
        break;
      default:
        return;
    }
    event.preventDefault();
    event.stopPropagation();
  };

  const shared = {
    value,
    placeholder: props.placeholder,
    "aria-label": props.label,
    "aria-autocomplete": "list" as const,
    "aria-controls": open ? listId : undefined,
    onKeyDown,
    onBlur: () => setCompletion(null),
  };

  return (
    <div className="space-y-1">
      <p className="text-caption text-muted-foreground">{props.label}</p>
      {mode === "path" ? (
        <Input
          {...shared}
          ref={(element: HTMLInputElement | null) => { ref.current = element; }}
          onFocus={(e) => sync(e.currentTarget)}
          onChange={(e) => { props.onChange(e.target.value); sync(e.currentTarget); }}
        />
      ) : (
        <Textarea
          {...shared}
          rows={8}
          ref={(element: HTMLTextAreaElement | null) => { ref.current = element; }}
          onClick={(e) => sync(e.currentTarget)}
          onChange={(e) => { props.onChange(e.target.value); sync(e.currentTarget); }}
        />
      )}
      {open && (
        <div
          ref={listRef}
          id={listId}
          role="listbox"
          aria-label="Variáveis disponíveis"
          className="max-h-64 overflow-y-auto rounded-lg border border-surface-border bg-popover p-1 shadow-md"
        >
          {options.map((option, index) => (
            <div key={option.path}>
              {option.group !== options[index - 1]?.group && (
                <p className="px-2 pt-2 pb-1 text-caption font-medium text-muted-foreground">
                  {option.group}
                  {option.maybe && <span className="font-normal text-warning"> · pode não existir</span>}
                </p>
              )}
              <button
                type="button"
                role="option"
                aria-selected={index === active}
                tabIndex={-1}
                title={option.path}
                // Keeps focus (and the caret) in the field while clicking.
                onMouseDown={(e) => e.preventDefault()}
                onMouseMove={() => setActive(index)}
                onClick={() => choose(option)}
                className={`block w-full rounded-md px-2 py-1 text-left ${index === active ? "bg-accent text-accent-foreground" : ""}`}
              >
                <span className="block truncate font-mono text-caption">{option.label}</span>
                {option.preview && <span className="block truncate text-caption text-muted-foreground">{option.preview}</span>}
              </button>
            </div>
          ))}
        </div>
      )}
      {!open && props.problems.map((problem) => (
        <p key={problem} className="text-caption break-words text-warning">{problem}</p>
      ))}
      {props.hint && <p className="text-caption text-muted-foreground">{props.hint}</p>}
    </div>
  );
}
