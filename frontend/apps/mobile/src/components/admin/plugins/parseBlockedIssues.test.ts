import { describe, it, expect } from "vitest";
import { parseBlockedIssues } from "./pluginConfigUtils";

// Shapes taken from internal/app/plugin/install.go - the wire format is a Go
// error string, so this parser is only as good as the cases it has seen.
describe("parseBlockedIssues", () => {
  it("extracts the findings of a critical analysis", () => {
    const msg = "rpc error: code = FailedPrecondition desc = plugin blocked: critical security issues found: [eval-usage child-process]";
    expect(parseBlockedIssues(msg)).toEqual(["eval-usage", "child-process"]);
  });

  it("returns the raw reason for refusals without a list", () => {
    const msg = "plugin blocked: theme.js contains forbidden pattern: fetch(";
    expect(parseBlockedIssues(msg)).toEqual(["theme.js contains forbidden pattern: fetch("]);
  });

  it("returns nothing when the message is about something else", () => {
    expect(parseBlockedIssues("connection refused")).toEqual([]);
    expect(parseBlockedIssues("")).toEqual([]);
  });

  // A blocked install with an empty list must not render an empty warning box
  // that says nothing.
  it("returns nothing for an empty list", () => {
    expect(parseBlockedIssues("plugin blocked: critical security issues found: []")).toEqual([]);
  });
});
