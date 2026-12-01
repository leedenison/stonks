import fs from "node:fs";
import path from "node:path";
import type { JsonObject, JsonValue } from "@bufbuild/protobuf";

// The helpers of a relative spec: one whose asserted outcome depends on how
// far its dates lie from today. Such a spec writes every date as it was on
// the anchor day of the recordings, and these helpers move it by the days
// since. Global setup reads those days from the proxy, so both helpers are
// called inside a test or a hook.

const isoDay = /^\d{4}-\d{2}-\d{2}$/;

function days(): number {
  const v = process.env.E2E_RELATIVE_DAYS;
  if (v === undefined) {
    throw new Error(
      "E2E_RELATIVE_DAYS is unset: call relDay and relStmt inside a test or a hook",
    );
  }
  return Number(v);
}

// relDay moves asOfAnchor, a YYYY-MM-DD day as of the anchor day, forward by
// the days since the anchor day.
export function relDay(asOfAnchor: string): string {
  const d = new Date(`${asOfAnchor}T00:00:00Z`);
  d.setUTCDate(d.getUTCDate() + days());
  return d.toISOString().slice(0, 10);
}

function moved(v: JsonValue): JsonValue {
  if (typeof v === "string") {
    return isoDay.test(v) ? relDay(v) : v;
  }
  if (Array.isArray(v)) {
    return v.map(moved);
  }
  if (v !== null && typeof v === "object") {
    return Object.fromEntries(Object.entries(v).map(([k, m]) => [k, moved(m)]));
  }
  return v;
}

// relStmt is the standard format statement in the fixture called name, with
// each of its days moved as relDay moves one.
export function relStmt(name: string): JsonObject {
  const file = path.resolve(__dirname, "..", "fixtures", name);
  const stmt = JSON.parse(fs.readFileSync(file, "utf8")) as JsonValue;
  if (stmt === null || typeof stmt !== "object" || Array.isArray(stmt)) {
    throw new Error(`${name} is not a statement`);
  }
  return moved(stmt) as JsonObject;
}
