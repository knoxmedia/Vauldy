import { afterEach, describe, expect, it } from "vitest";
import { mediaPosterSrc, optimizationAssetRecorded, withAccessToken, type MediaItem } from "./client";

const item = (fields: Partial<MediaItem>): MediaItem => ({
  id: 1, library_id: 1, file_id: "f", title: "t", file_path: "p", file_type: "video",
  duration: 0, width: 0, height: 0, format: "", status: "active", ...fields,
});

describe("optimizationAssetRecorded", () => {
  it("prefers the new field while preserving false", () => {
    expect(optimizationAssetRecorded(item({ optimization_asset_recorded: false, optimization_available: true }))).toBe(false);
  });

  it("falls back to the old-server alias", () => {
    expect(optimizationAssetRecorded(item({ optimization_available: true }))).toBe(true);
  });

  it("is conservative when neither field exists", () => {
    expect(optimizationAssetRecorded(item({}))).toBe(false);
  });
});

describe("MediaItem zero values", () => {
  it("preserves completed zero", () => {
    const media = item({ completed: 0 });
    expect(media.completed ?? 1).toBe(0);
  });
});

describe("withAccessToken context path", () => {
  afterEach(() => {
    delete (window as { __CONTEXT_PATH__?: string }).__CONTEXT_PATH__;
  });

  it("prefixes root-absolute /uploads/ paths for sub-path deploys", () => {
    (window as { __CONTEXT_PATH__?: string }).__CONTEXT_PATH__ = "/powermedia";
    expect(withAccessToken("/uploads/posters/1.jpg")).toBe("/powermedia/uploads/posters/1.jpg");
    expect(mediaPosterSrc(item({ poster_url: "/uploads/posters/objects/sha256/aa/bb.jpg" }))).toBe(
      "/powermedia/uploads/posters/objects/sha256/aa/bb.jpg",
    );
  });

  it("leaves /uploads/ unchanged at root deploy", () => {
    expect(withAccessToken("/uploads/avatars/user-1.png")).toBe("/uploads/avatars/user-1.png");
  });
});
