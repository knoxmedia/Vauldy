/** Per-category uploadable extensions (mirrors pkg/fileutil defaults). */
export type UploadExtensionLists = {
  video: string[];
  audio: string[];
  image: string[];
  document: string[];
};

/** Built-in defaults used until GET /api/v1/upload/extensions responds. */
export const DEFAULT_UPLOAD_EXTENSIONS: UploadExtensionLists = {
  video: [
    ".mp4", ".m4v", ".mkv", ".webm", ".avi", ".mov", ".wmv", ".flv", ".f4v",
    ".mpeg", ".mpg", ".mpe", ".m2v", ".mpv",
    ".ts", ".m2ts", ".mts", ".tp", ".trp", ".vob", ".mod", ".tod",
    ".3gp", ".3g2", ".ogv", ".divx", ".xvid", ".asf",
    ".rm", ".rmvb", ".mxf", ".wtv", ".dvr-ms",
  ],
  audio: [
    ".mp3", ".flac", ".wav", ".aac", ".ogg", ".oga", ".opus",
    ".m4a", ".wma", ".aiff", ".aif", ".ape", ".wv", ".mka",
    ".ac3", ".eac3", ".dts", ".dtshd", ".mp2", ".amr",
    ".ra", ".tak", ".tta", ".caf", ".dsf", ".dff",
  ],
  image: [
    ".jpg", ".jpeg", ".png", ".gif", ".webp", ".bmp", ".heic", ".heif",
    ".tif", ".tiff", ".svg",
    ".cr2", ".nef", ".arw", ".dng", ".raf", ".orf", ".rw2",
  ],
  document: [
    ".pdf", ".doc", ".docx", ".xls", ".xlsx", ".ppt", ".pptx",
    ".txt", ".md", ".mdx", ".html", ".htm", ".csv", ".rtf",
    ".epub", ".mobi", ".azw", ".azw3",
  ],
};

function joinExts(exts: string[]): string {
  return exts.filter(Boolean).join(",");
}

function allExts(lists: UploadExtensionLists): string {
  return joinExts([...lists.video, ...lists.audio, ...lists.image, ...lists.document]);
}

/**
 * File-picker `accept` string for a library type.
 *
 * - photo / music / document → only that category
 * - movie / tv / anime → video
 * - video（其他影片）, mixed, unknown, or no library → every uploadable format
 */
export function uploadAcceptForLibraryType(
  libraryType: string | undefined | null,
  lists: UploadExtensionLists = DEFAULT_UPLOAD_EXTENSIONS,
): string {
  const t = (libraryType || "").trim().toLowerCase();
  switch (t) {
    case "photo":
    case "image":
    case "images":
      return joinExts(lists.image);
    case "music":
    case "audio":
      return joinExts(lists.audio);
    case "document":
    case "documents":
    case "doc":
      return joinExts(lists.document);
    case "movie":
    case "movies":
    case "tv":
    case "television":
    case "series":
    case "anime":
      return joinExts(lists.video);
    case "video":
    case "videos":
    case "mixed":
    case "other":
    default:
      // 其他影片 / no library selected / unrecognized → allow everything the
      // server can ingest (video + audio + image + document).
      return allExts(lists);
  }
}

/** True when `fileName` has an extension listed in `accept` (comma-separated). */
export function fileMatchesAccept(fileName: string, accept: string): boolean {
  const patterns = accept
    .split(",")
    .map((s) => s.trim().toLowerCase())
    .filter(Boolean);
  if (patterns.length === 0) return true;
  const lower = fileName.toLowerCase();
  return patterns.some((p) => {
    if (p.startsWith(".")) return lower.endsWith(p);
    if (p.includes("/")) {
      // MIME-style entry: only a weak match on the file name suffix is possible
      // without reading the file; treat as non-restrictive for that entry.
      return false;
    }
    return lower.endsWith(`.${p}`);
  });
}
