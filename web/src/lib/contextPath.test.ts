import { afterEach, describe, expect, it } from "vitest";
import { getContextPath, withContext } from "./contextPath";

function setContextPath(value?: string) {
  if (value === undefined) {
    delete (window as { __CONTEXT_PATH__?: string }).__CONTEXT_PATH__;
  } else {
    (window as { __CONTEXT_PATH__?: string }).__CONTEXT_PATH__ = value;
  }
}

afterEach(() => {
  setContextPath(undefined);
});

describe("getContextPath", () => {
  it("returns empty when unset (root deploy)", () => {
    setContextPath(undefined);
    expect(getContextPath()).toBe("");
  });

  it("normalizes leading/trailing slashes", () => {
    setContextPath("/powermedia/");
    expect(getContextPath()).toBe("/powermedia");
    setContextPath("powermedia");
    expect(getContextPath()).toBe("/powermedia");
    setContextPath("/");
    expect(getContextPath()).toBe("");
  });
});

describe("withContext", () => {
  it("is identity at root", () => {
    setContextPath(undefined);
    expect(withContext("/api/v1/x")).toBe("/api/v1/x");
    expect(withContext("/uploads/a.jpg")).toBe("/uploads/a.jpg");
  });

  it("prefixes root-absolute paths", () => {
    setContextPath("/powermedia");
    expect(withContext("/api/v1/x")).toBe("/powermedia/api/v1/x");
    expect(withContext("/uploads/posters/1.jpg")).toBe("/powermedia/uploads/posters/1.jpg");
  });

  it("leaves relative and already-prefixed paths alone", () => {
    setContextPath("/powermedia");
    expect(withContext("relative")).toBe("relative");
    expect(withContext("/powermedia/api/v1/x")).toBe("/powermedia/api/v1/x");
    expect(withContext("")).toBe("");
  });
});
