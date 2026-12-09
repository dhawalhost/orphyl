import { useId } from "react";
import { Plus, Trash2 } from "lucide-react";
import {
  defaultForSchema,
  formatPointer,
  matchRefRule,
} from "../lib/api";
import type { DefinitionItem, JSONSchema, Kind } from "../types/api";

interface SchemaFormFieldProps {
  kind: Kind;
  schema: JSONSchema | undefined;
  tokens: string[];
  value: unknown;
  required: boolean;
  definitions: DefinitionItem[];
  onChange: (tokens: string[], nextVal: unknown, remove?: boolean) => void;
}

export function SchemaFormField({
  kind,
  schema,
  tokens,
  value,
  required,
  definitions,
  onChange,
}: SchemaFormFieldProps) {
  const fieldId = useId();
  const ptr = formatPointer(tokens);
  const fieldName = ptr || "spec";
  const label = tokens.length ? tokens[tokens.length - 1] : "spec";
  const refRule = ptr ? matchRefRule(kind, ptr) : null;

  if (refRule) {
    const matches = definitions.filter((d) => d.kind === refRule.target_kind);
    const curRef =
      value && typeof value === "object" && "kind" in (value as Record<string, unknown>)
        ? `${(value as { kind: string }).kind}/${(value as { id: string }).id}@${(value as { version: string }).version}`
        : "";
    return (
      <label className="flex flex-col gap-1">
        <span className="text-xs font-semibold text-slate-600">
          {label} <span className="font-mono text-blue-700">(Ref → {refRule.target_kind})</span>
          {required ? " *" : ""}
        </span>
        {matches.length > 0 ? (
          <select
            id={fieldId}
            name={fieldName}
            value={matches.some((m) => m.ref === curRef) ? curRef : ""}
            onChange={(e) => {
              if (!e.target.value) {
                onChange(tokens, undefined, true);
              } else {
                const picked = matches.find((m) => m.ref === e.target.value);
                if (picked) {
                  onChange(tokens, {
                    kind: picked.kind,
                    id: picked.id,
                    version: picked.version,
                  });
                }
              }
            }}
            className="rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 text-sm text-slate-900"
          >
            {!required && <option value="">(none)</option>}
            {matches.map((m) => (
              <option key={m.ref} value={m.ref}>
                {m.ref} (kindVersion {m.kindVersion})
              </option>
            ))}
          </select>
        ) : (
          <div className="rounded-lg border border-amber-200 bg-amber-50 px-2.5 py-1.5 text-xs text-amber-800">
            No {refRule.target_kind} snapshots loaded yet
          </div>
        )}
      </label>
    );
  }

  if (schema?.type === "object" && schema.properties) {
    const rec = value && typeof value === "object" && !Array.isArray(value)
      ? (value as Record<string, unknown>)
      : {};
    const reqSet = new Set(schema.required ?? []);
    const inner = (
      <div className="flex flex-col gap-3">
        {Object.entries(schema.properties).map(([key, propSchema]) => (
          <SchemaFormField
            key={key}
            kind={kind}
            schema={propSchema}
            tokens={[...tokens, key]}
            value={rec[key]}
            required={reqSet.has(key)}
            definitions={definitions}
            onChange={onChange}
          />
        ))}
      </div>
    );
    if (tokens.length === 0) return inner;
    return (
      <div className="rounded-lg border border-slate-200 bg-slate-50/70 p-3">
        <div className="mb-2 text-xs font-semibold uppercase tracking-wide text-slate-600">
          {label}
        </div>
        {inner}
      </div>
    );
  }

  // Dynamic map object (additionalProperties without fixed properties)
  if (schema?.type === "object" && !schema.properties) {
    const mapObj =
      value && typeof value === "object" && !Array.isArray(value)
        ? (value as Record<string, unknown>)
        : {};
    const ap =
      typeof schema.additionalProperties === "object"
        ? schema.additionalProperties
        : undefined;
    const isNum = ap?.type === "number" || ap?.type === "integer";

    return (
      <div className="rounded-lg border border-slate-200 bg-slate-50/70 p-3">
        <div className="mb-2 flex items-center justify-between">
          <span className="text-xs font-semibold uppercase tracking-wide text-slate-600">
            {label} (map)
          </span>
          <button
            type="button"
            onClick={() => {
              let idx = 1;
              while (Object.prototype.hasOwnProperty.call(mapObj, `key_${idx}`)) idx++;
              onChange(tokens, { ...mapObj, [`key_${idx}`]: isNum ? 0 : "" });
            }}
            className="inline-flex items-center gap-1 rounded-md border border-slate-200 bg-white px-2 py-1 text-xs font-medium text-slate-700 hover:bg-slate-50"
          >
            <Plus className="h-3.5 w-3.5" /> Add Entry
          </button>
        </div>
        <div className="flex flex-col gap-2">
          {Object.entries(mapObj).map(([mk, mv], idx) => (
            <div key={mk} className="grid grid-cols-[1fr_1fr_auto] items-center gap-2">
              <input
                id={`${fieldId}-k-${idx}`}
                name={`${fieldName}/key/${idx}`}
                type="text"
                defaultValue={mk}
                onBlur={(e) => {
                  const nk = e.target.value.trim();
                  if (!nk || nk === mk) return;
                  const next: Record<string, unknown> = {};
                  for (const [k, v] of Object.entries(mapObj)) {
                    next[k === mk ? nk : k] = v;
                  }
                  onChange(tokens, next);
                }}
                className="rounded-md border border-slate-200 bg-white px-2.5 py-1.5 text-xs font-mono"
              />
              <input
                id={`${fieldId}-v-${idx}`}
                name={`${fieldName}/val/${idx}`}
                type={isNum ? "number" : "text"}
                step={ap?.type === "number" ? "any" : "1"}
                value={String(mv ?? "")}
                onChange={(e) => {
                  const next = {
                    ...mapObj,
                    [mk]: isNum ? Number(e.target.value) : e.target.value,
                  };
                  onChange(tokens, next);
                }}
                className="rounded-md border border-slate-200 bg-white px-2.5 py-1.5 text-xs font-mono"
              />
              <button
                type="button"
                onClick={() => {
                  const next = { ...mapObj };
                  delete next[mk];
                  onChange(tokens, next);
                }}
                className="rounded-md border border-slate-200 bg-white p-1.5 text-slate-500 hover:text-red-600"
                title="Remove entry"
              >
                <Trash2 className="h-3.5 w-3.5" />
              </button>
            </div>
          ))}
        </div>
      </div>
    );
  }

  if (schema?.type === "array") {
    const arr = Array.isArray(value) ? value : [];
    return (
      <div className="rounded-lg border border-slate-200 bg-slate-50/70 p-3">
        <div className="mb-2 flex items-center justify-between">
          <span className="text-xs font-semibold uppercase tracking-wide text-slate-600">
            {label} (array)
          </span>
          <button
            type="button"
            onClick={() => {
              const itemDefault = defaultForSchema(
                kind,
                schema.items,
                formatPointer([...tokens, String(arr.length)]),
                definitions,
              );
              onChange(tokens, [...arr, itemDefault]);
            }}
            className="inline-flex items-center gap-1 rounded-md border border-slate-200 bg-white px-2 py-1 text-xs font-medium text-slate-700 hover:bg-slate-50"
          >
            <Plus className="h-3.5 w-3.5" /> Add Item
          </button>
        </div>
        <div className="flex flex-col gap-2">
          {arr.map((item, idx) => (
            <div key={idx} className="rounded-lg border border-slate-200 bg-white p-2.5">
              <div className="mb-2 flex items-center justify-between">
                <span className="font-mono text-xs font-semibold text-slate-500">#{idx}</span>
                <button
                  type="button"
                  onClick={() => {
                    const next = arr.filter((_, i) => i !== idx);
                    onChange(tokens, next);
                  }}
                  className="inline-flex items-center gap-1 text-xs text-slate-500 hover:text-red-600"
                >
                  <Trash2 className="h-3.5 w-3.5" /> Remove
                </button>
              </div>
              <SchemaFormField
                kind={kind}
                schema={schema.items}
                tokens={[...tokens, String(idx)]}
                value={item}
                required={true}
                definitions={definitions}
                onChange={onChange}
              />
            </div>
          ))}
        </div>
      </div>
    );
  }

  if (Array.isArray(schema?.enum)) {
    return (
      <label className="flex flex-col gap-1">
        <span className="text-xs font-semibold text-slate-600">
          {label}
          {required ? " *" : ""}
        </span>
        <select
          id={fieldId}
          name={fieldName}
          value={String(value ?? schema.enum[0] ?? "")}
          onChange={(e) => onChange(tokens, e.target.value)}
          className="rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 text-sm"
        >
          {schema.enum.map((ev) => (
            <option key={String(ev)} value={String(ev)}>
              {String(ev)}
            </option>
          ))}
        </select>
      </label>
    );
  }

  if (schema?.type === "boolean") {
    return (
      <label className="flex items-center justify-between rounded-lg border border-slate-200 bg-white px-3 py-2">
        <span className="text-xs font-semibold text-slate-700">
          {label}
          {required ? " *" : ""}
        </span>
        <input
          id={fieldId}
          name={fieldName}
          type="checkbox"
          checked={Boolean(value)}
          onChange={(e) => onChange(tokens, e.target.checked)}
          className="h-4 w-4 accent-blue-600"
        />
      </label>
    );
  }

  if (schema?.type === "integer" || schema?.type === "number") {
    return (
      <label className="flex flex-col gap-1">
        <span className="text-xs font-semibold text-slate-600">
          {label}
          {required ? " *" : ""}
        </span>
        <input
          id={fieldId}
          name={fieldName}
          type="number"
          step={schema.type === "number" ? "any" : "1"}
          value={value === undefined ? "" : String(value)}
          onChange={(e) => {
            if (e.target.value === "") {
              if (!required) onChange(tokens, undefined, true);
              return;
            }
            onChange(tokens, Number(e.target.value));
          }}
          className="rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 text-sm font-mono"
        />
      </label>
    );
  }

  return (
    <label className="flex flex-col gap-1">
      <span className="text-xs font-semibold text-slate-600">
        {label}
        {required ? " *" : ""}
      </span>
      <input
        id={fieldId}
        name={fieldName}
        type="text"
        value={value === undefined ? "" : String(value)}
        onChange={(e) => {
          if (e.target.value === "" && !required) {
            onChange(tokens, undefined, true);
          } else {
            onChange(tokens, e.target.value);
          }
        }}
        className="rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 text-sm"
      />
    </label>
  );
}
