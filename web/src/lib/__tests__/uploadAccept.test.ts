import { describe, expect, it } from "vitest";
import {
  DEFAULT_UPLOAD_EXTENSIONS,
  fileMatchesAccept,
  uploadAcceptForLibraryType,
} from "../uploadAccept";

const lists = DEFAULT_UPLOAD_EXTENSIONS;

describe("uploadAcceptForLibraryType", () => {
  it("restricts photo libraries to images", () => {
    const accept = uploadAcceptForLibraryType("photo", lists);
    expect(accept).toBe(lists.image.join(","));
    expect(fileMatchesAccept("a.jpg", accept)).toBe(true);
    expect(fileMatchesAccept("a.mp4", accept)).toBe(false);
  });

  it("restricts music libraries to audio", () => {
    const accept = uploadAcceptForLibraryType("music", lists);
    expect(accept).toBe(lists.audio.join(","));
    expect(fileMatchesAccept("song.flac", accept)).toBe(true);
    expect(fileMatchesAccept("song.mp4", accept)).toBe(false);
  });

  it("restricts document libraries to documents", () => {
    const accept = uploadAcceptForLibraryType("document", lists);
    expect(accept).toBe(lists.document.join(","));
    expect(fileMatchesAccept("report.pdf", accept)).toBe(true);
    expect(fileMatchesAccept("report.mp4", accept)).toBe(false);
  });

  it("restricts movie/tv/anime libraries to video", () => {
    for (const type of ["movie", "tv", "anime"]) {
      const accept = uploadAcceptForLibraryType(type, lists);
      expect(accept).toBe(lists.video.join(","));
      expect(fileMatchesAccept("film.mkv", accept)).toBe(true);
      expect(fileMatchesAccept("film.jpg", accept)).toBe(false);
    }
  });

  it("allows every category for 其他影片 (video) and when no library is chosen", () => {
    const expected = [
      ...lists.video,
      ...lists.audio,
      ...lists.image,
      ...lists.document,
    ].join(",");
    expect(uploadAcceptForLibraryType("video", lists)).toBe(expected);
    expect(uploadAcceptForLibraryType(undefined, lists)).toBe(expected);
    expect(uploadAcceptForLibraryType("", lists)).toBe(expected);
    expect(uploadAcceptForLibraryType("unknown-type", lists)).toBe(expected);
    expect(fileMatchesAccept("a.docx", uploadAcceptForLibraryType("video", lists))).toBe(true);
    expect(fileMatchesAccept("a.png", uploadAcceptForLibraryType(undefined, lists))).toBe(true);
  });
});

describe("fileMatchesAccept", () => {
  it("returns true when accept is empty", () => {
    expect(fileMatchesAccept("anything.xyz", "")).toBe(true);
  });

  it("is case-insensitive on the file name", () => {
    expect(fileMatchesAccept("Photo.JPG", ".jpg,.png")).toBe(true);
  });
});
