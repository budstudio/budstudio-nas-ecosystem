import { describe, expect, it } from "vitest";
import {
  brandColorTriplets,
  hexToRgbTriplet,
  normalizeThemeMode,
  resolveTheme,
} from "@/lib/branding";
import { describeEvent, mergeEvents, parseNasEvent } from "@/lib/events";
import {
  clampPercent,
  formatBps,
  formatBytes,
  formatDuration,
  formatPercent,
} from "@/lib/format";
import { can, permissionMatches } from "@/lib/permissions";
import type { NasEvent } from "@/types/api";

describe("format helpers", () => {
  it("formats bytes with IEC units", () => {
    expect(formatBytes(0)).toBe("0 B");
    expect(formatBytes(1024)).toBe("1.0 KiB");
    expect(formatBytes(1024 * 1024 * 2.5)).toBe("2.5 MiB");
    expect(formatBytes(Number.NaN)).toBe("—");
  });

  it("formats throughput and percentages", () => {
    expect(formatBps(1536)).toBe("1.5 KiB/s");
    expect(formatPercent(42.345)).toBe("42.3%");
    expect(formatPercent(12, 0)).toBe("12%");
    expect(clampPercent(-5)).toBe(0);
    expect(clampPercent(150)).toBe(100);
  });

  it("formats durations with compact units", () => {
    expect(formatDuration(75)).toBe("1m 15s");
    expect(formatDuration(3 * 3600 + 12 * 60)).toBe("3h 12m");
    expect(formatDuration(2 * 86400 + 3600)).toBe("2d 1h 0m");
  });
});

describe("permission matching", () => {
  it("supports exact, wildcard and level patterns", () => {
    expect(permissionMatches("network:read", "network:read")).toBe(true);
    expect(permissionMatches("*", "storage:write")).toBe(true);
    expect(permissionMatches("network:*", "network:write")).toBe(true);
    expect(permissionMatches("*:admin", "files:admin")).toBe(true);
    expect(permissionMatches("network:read", "network:write")).toBe(false);
    expect(permissionMatches("network", "network:read")).toBe(false);
  });

  it("aggregates a granted list with default deny", () => {
    const granted = ["dashboard:read", "network:*"];
    expect(can(granted, "network:write")).toBe(true);
    expect(can(granted, "storage:read")).toBe(false);
  });
});

describe("event stream helpers", () => {
  const base: NasEvent = {
    id: 1,
    type: "auth.login",
    module: "core",
    at: "2026-12-26T12:00:00Z",
    data: { user: "alice", ip: "192.0.2.10" },
  };

  it("parses valid events and rejects malformed payloads", () => {
    expect(parseNasEvent(JSON.stringify(base))).toEqual(base);
    expect(parseNasEvent("not json")).toBeNull();
    expect(parseNasEvent(JSON.stringify({ id: "x", type: "auth.login" }))).toBeNull();
  });

  it("merges events by id, newest first, limited", () => {
    const newer: NasEvent = { ...base, id: 3, type: "storage.alert" };
    const older: NasEvent = { ...base, id: 2 };
    const merged = mergeEvents([base], [newer, older], 2);
    expect(merged.map((event) => event.id)).toEqual([3, 2]);
  });

  it("describes login events with user and ip", () => {
    const description = describeEvent(base);
    expect(description.title).toBe("Login realizado");
    expect(description.detail).toContain("alice");
    expect(description.detail).toContain("192.0.2.10");
  });
});

describe("branding helpers", () => {
  it("converts hex colors into rgb triplets", () => {
    expect(hexToRgbTriplet("#fff")).toBe("255 255 255");
    expect(hexToRgbTriplet("#0070f3")).toBe("0 112 243");
    expect(hexToRgbTriplet("blue")).toBeNull();
  });

  it("keeps only decorative brand colors", () => {
    expect(brandColorTriplets({ primary: "#007cf0", accent: "#0df", background: "#000" })).toEqual({
      primary: "0 124 240",
      accent: "0 221 255",
    });
  });

  it("resolves stored and system theme modes", () => {
    expect(resolveTheme("system", true)).toBe("dark");
    expect(resolveTheme("system", false)).toBe("light");
    expect(normalizeThemeMode("dark")).toBe("dark");
    expect(normalizeThemeMode("neon")).toBeNull();
  });
});
