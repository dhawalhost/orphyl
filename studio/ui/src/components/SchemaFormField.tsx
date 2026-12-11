import { useId } from "react";
import { Plus, Trash2 } from "lucide-react";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { NativeSelect } from "@/components/ui/native-select";
import { Switch } from "@/components/ui/switch";
import { defaultForSchema, formatPointer, matchRefRule } from "@/lib/api";
import type { DefinitionItem, JSONSchema, Kind } from "@/types/api";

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
      <div className="flex flex-col gap-1.5">
        <label htmlFor={fieldId} className="text-xs font-semibold text-muted-foreground">
          {label} <span className="font-mono text-accent-text">(Ref → {refRule.target_kind})</span>
          {required ? " *" : ""}
        </label>
        {matches.length > 0 ? (
          <NativeSelect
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
          >
            {!required && <option value="">(none)</option>}
            {matches.map((m) => (
              <option key={m.ref} value={m.ref}>
                {m.ref} (kindVersion {m.kindVersion})
              </option>
            ))}
          </NativeSelect>
        ) : (
          <Alert variant="warning">No {refRule.target_kind} snapshots loaded yet</Alert>
        )}
      </div>
    );
  }

  if (schema?.type === "object" && schema.properties) {
    const rec =
      value && typeof value === "object" && !Array.isArray(value)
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
      <div className="rounded-lg border border-border bg-surface-subtle p-3.5">
        <div className="mb-2.5 text-xs font-semibold uppercase tracking-wide text-muted-foreground">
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
      <div className="rounded-lg border border-border bg-surface-subtle p-3.5">
        <div className="mb-2.5 flex items-center justify-between">
          <span className="text-xs font-semibold uppercase tracking-wide text-muted-foreground">
            {label} (map)
          </span>
          <Button
            type="button"
            variant="outline"
            size="xs"
            onClick={() => {
              let idx = 1;
              while (Object.prototype.hasOwnProperty.call(mapObj, `key_${idx}`)) idx++;
              onChange(tokens, { ...mapObj, [`key_${idx}`]: isNum ? 0 : "" });
            }}
          >
            <Plus className="h-3.5 w-3.5" /> Add Entry
          </Button>
        </div>
        <div className="flex flex-col gap-2">
          {Object.entries(mapObj).map(([mk, mv], idx) => (
            <div key={mk} className="grid grid-cols-[1fr_1fr_auto] items-center gap-2">
              <Input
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
                className="h-8 font-mono"
              />
              <Input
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
                className="h-8 font-mono"
              />
              <Button
                type="button"
                variant="ghost"
                size="icon"
                onClick={() => {
                  const next = { ...mapObj };
                  delete next[mk];
                  onChange(tokens, next);
                }}
                className="h-8 w-8 text-muted-foreground hover:text-rose-500"
                title="Remove entry"
              >
                <Trash2 className="h-3.5 w-3.5" />
              </Button>
            </div>
          ))}
        </div>
      </div>
    );
  }

  if (schema?.type === "array") {
    const arr = Array.isArray(value) ? value : [];
    return (
      <div className="rounded-lg border border-border bg-surface-subtle p-3.5">
        <div className="mb-2.5 flex items-center justify-between">
          <span className="text-xs font-semibold uppercase tracking-wide text-muted-foreground">
            {label} (array)
          </span>
          <Button
            type="button"
            variant="outline"
            size="xs"
            onClick={() => {
              const itemDefault = defaultForSchema(
                kind,
                schema.items,
                formatPointer([...tokens, String(arr.length)]),
                definitions,
              );
              onChange(tokens, [...arr, itemDefault]);
            }}
          >
            <Plus className="h-3.5 w-3.5" /> Add Item
          </Button>
        </div>
        <div className="flex flex-col gap-2">
          {arr.map((item, idx) => (
            <div key={idx} className="rounded-lg border border-border bg-card p-3">
              <div className="mb-2 flex items-center justify-between">
                <span className="font-mono text-xs font-semibold text-muted-foreground">#{idx}</span>
                <Button
                  type="button"
                  variant="ghost"
                  size="xs"
                  onClick={() => {
                    const next = arr.filter((_, i) => i !== idx);
                    onChange(tokens, next);
                  }}
                  className="text-muted-foreground hover:text-rose-500"
                >
                  <Trash2 className="h-3.5 w-3.5" /> Remove
                </Button>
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
      <div className="flex flex-col gap-1.5">
        <label htmlFor={fieldId} className="text-xs font-semibold text-muted-foreground">
          {label}
          {required ? " *" : ""}
        </label>
        <NativeSelect
          id={fieldId}
          name={fieldName}
          value={String(value ?? schema.enum[0] ?? "")}
          onChange={(e) => onChange(tokens, e.target.value)}
        >
          {schema.enum.map((ev) => (
            <option key={String(ev)} value={String(ev)}>
              {String(ev)}
            </option>
          ))}
        </NativeSelect>
      </div>
    );
  }

  if (schema?.type === "boolean") {
    return (
      <div className="flex items-center justify-between rounded-lg border border-border bg-surface-subtle px-3.5 py-2.5">
        <label htmlFor={fieldId} className="text-xs font-semibold text-foreground cursor-pointer">
          {label}
          {required ? " *" : ""}
        </label>
        <Switch
          id={fieldId}
          checked={Boolean(value)}
          onCheckedChange={(checked) => onChange(tokens, checked)}
        />
      </div>
    );
  }

  if (schema?.type === "integer" || schema?.type === "number") {
    return (
      <div className="flex flex-col gap-1.5">
        <label htmlFor={fieldId} className="text-xs font-semibold text-muted-foreground">
          {label}
          {required ? " *" : ""}
        </label>
        <Input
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
          className="font-mono"
        />
      </div>
    );
  }

  return (
    <div className="flex flex-col gap-1.5">
      <label htmlFor={fieldId} className="text-xs font-semibold text-muted-foreground">
        {label}
        {required ? " *" : ""}
      </label>
      <Input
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
      />
    </div>
  );
}
