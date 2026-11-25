import {
  parse as parseJSON,
  stringify as encode,
  isLosslessNumber,
} from "lossless-json";

// Keep ordinary counts as numbers and large PostgreSQL identifiers as exact decimal strings.
export function parse<T>(text: string): T {
  return parseJSON(text, (_key, value) => {
    if (!isLosslessNumber(value)) return value;
    const n = Number(value.value);
    return /^-?\d+$/.test(value.value) && !Number.isSafeInteger(n)
      ? value.value
      : n;
  }) as T;
}
export function stringify(value: unknown): string {
  return encode(value) ?? "null";
}
