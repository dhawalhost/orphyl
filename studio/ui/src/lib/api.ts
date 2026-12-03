import type {
  DefinitionItem,
  EngineError,
  JSONSchema,
  Kind,
  ReferenceRule,
} from "../types/api";

export function formatEngineError(payload: unknown): string {
  if (!payload || typeof payload !== "object") {
    return "Request failed";
  }
  const err = payload as Partial<EngineError> & { error?: string };
  if (err.code) {
    const parts = [`[${err.code}]`];
    if (err.artifact) parts.push(err.artifact);
    if (err.path) parts.push(`(${err.path})`);
    parts.push(err.message ?? "");
    return parts.join(" ");
  }
  return err.error ?? JSON.stringify(payload);
}

export async function apiRequest<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(path, {
    ...init,
    headers: {
      "Content-Type": "application/json",
      ...(init?.headers ?? {}),
    },
  });
  const text = await res.text();
  let parsed: unknown = {};
  try {
    parsed = text ? JSON.parse(text) : {};
  } catch {
    parsed = { error: text };
  }
  if (!res.ok) {
    throw new Error(formatEngineError(parsed));
  }
  return parsed as T;
}

export function unescapeToken(tok: string): string {
  return tok.replace(/~1/g, "/").replace(/~0/g, "~");
}

export function parsePointer(ptr: string): string[] {
  if (!ptr) return [];
  return ptr.slice(1).split("/").map(unescapeToken);
}

export function formatPointer(tokens: string[]): string {
  if (!tokens.length) return "";
  return (
    "/" +
    tokens
      .map((t) => String(t).replace(/~/g, "~0").replace(/\//g, "~1"))
      .join("/")
  );
}

export function cloneJSON<T>(value: T): T {
  return JSON.parse(JSON.stringify(value)) as T;
}

export function getAtTokens(obj: unknown, tokens: string[]): unknown {
  let cur: unknown = obj;
  for (const t of tokens) {
    if (cur === null || typeof cur !== "object") return undefined;
    cur = (cur as Record<string, unknown>)[t];
  }
  return cur;
}

export function setAtTokens(
  root: Record<string, unknown>,
  tokens: string[],
  value: unknown,
): Record<string, unknown> {
  const next = cloneJSON(root);
  let cur: Record<string, unknown> = next;
  for (let i = 0; i < tokens.length - 1; i++) {
    const t = tokens[i];
    const child = cur[t];
    if (child === null || typeof child !== "object" || Array.isArray(child)) {
      cur[t] = {};
    }
    cur = cur[t] as Record<string, unknown>;
  }
  cur[tokens[tokens.length - 1]] = value;
  return next;
}

export function deleteAtTokens(
  root: Record<string, unknown>,
  tokens: string[],
): Record<string, unknown> {
  const next = cloneJSON(root);
  const stack: Array<[Record<string, unknown>, string]> = [];
  let cur: unknown = next;
  for (let i = 0; i < tokens.length - 1; i++) {
    if (!cur || typeof cur !== "object" || Array.isArray(cur)) return next;
    const rec = cur as Record<string, unknown>;
    stack.push([rec, tokens[i]]);
    cur = rec[tokens[i]];
  }
  if (cur && typeof cur === "object" && !Array.isArray(cur)) {
    delete (cur as Record<string, unknown>)[tokens[tokens.length - 1]];
  }
  for (let i = stack.length - 1; i >= 0; i--) {
    const [parent, key] = stack[i];
    const child = parent[key];
    if (
      child &&
      typeof child === "object" &&
      !Array.isArray(child) &&
      Object.keys(child).length === 0
    ) {
      delete parent[key];
    } else {
      break;
    }
  }
  return next;
}

export function collectValuesWildcard(doc: unknown, tokens: string[]): unknown[] {
  if (!tokens.length) return doc === undefined ? [] : [doc];
  const [head, ...rest] = tokens;
  if (head === "*") {
    if (Array.isArray(doc)) {
      return doc.flatMap((el) => collectValuesWildcard(el, rest));
    }
    if (doc && typeof doc === "object") {
      return Object.keys(doc)
        .sort()
        .flatMap((k) =>
          collectValuesWildcard((doc as Record<string, unknown>)[k], rest),
        );
    }
    return [];
  }
  if (!doc || typeof doc !== "object" || Array.isArray(doc)) return [];
  const rec = doc as Record<string, unknown>;
  if (!(head in rec)) return [];
  return collectValuesWildcard(rec[head], rest);
}

export function matchRefRule(kind: Kind, ptr: string): ReferenceRule | null {
  for (const rule of kind.spec.references ?? []) {
    const rToks = parsePointer(rule.path);
    const pToks = parsePointer(ptr);
    if (rToks.length !== pToks.length) continue;
    let ok = true;
    for (let i = 0; i < rToks.length; i++) {
      if (rToks[i] !== "*" && rToks[i] !== pToks[i]) {
        ok = false;
        break;
      }
    }
    if (ok) return rule;
  }
  return null;
}

export function defaultForSchema(
  kind: Kind,
  schema: JSONSchema | undefined,
  ptr: string,
  definitions: DefinitionItem[],
): unknown {
  if (!schema || typeof schema !== "object") return "";
  const refRule = ptr ? matchRefRule(kind, ptr) : null;
  if (refRule) {
    const match = definitions.find((d) => d.kind === refRule.target_kind);
    return match
      ? { kind: match.kind, id: match.id, version: match.version }
      : { kind: refRule.target_kind, id: "", version: "1.0.0" };
  }
  if (schema.const !== undefined) return schema.const;
  if (Array.isArray(schema.enum) && schema.enum.length > 0) return schema.enum[0];
  if (schema.type === "boolean") return false;
  if (schema.type === "integer") return schema.minimum ?? 1;
  if (schema.type === "number") return schema.minimum ?? 0;
  if (schema.type === "array") {
    const count = schema.minItems && schema.minItems > 0 ? schema.minItems : 0;
    const arr: unknown[] = [];
    for (let i = 0; i < count; i++) {
      arr.push(
        defaultForSchema(
          kind,
          schema.items,
          formatPointer([...parsePointer(ptr), String(i)]),
          definitions,
        ),
      );
    }
    return arr;
  }
  if (schema.type === "object" || schema.properties) {
    const obj: Record<string, unknown> = {};
    const props = schema.properties ?? {};
    const req = new Set(schema.required ?? []);
    for (const k of Object.keys(props)) {
      if (req.has(k)) {
        obj[k] = defaultForSchema(
          kind,
          props[k],
          formatPointer([...parsePointer(ptr), k]),
          definitions,
        );
      }
    }
    return obj;
  }
  return "";
}

export function findSubSchema(
  schema: JSONSchema | undefined,
  tokens: string[],
): JSONSchema | undefined {
  let cur = schema;
  for (const tok of tokens) {
    if (!cur?.properties?.[tok]) return undefined;
    cur = cur.properties[tok];
  }
  return cur;
}

export function downloadJsonFile(filename: string, text: string): void {
  const blob = new Blob([text + "\n"], { type: "application/json" });
  const a = document.createElement("a");
  a.href = URL.createObjectURL(blob);
  a.download = filename;
  a.click();
  URL.revokeObjectURL(a.href);
}
