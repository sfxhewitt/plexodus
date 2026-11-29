// Copies of a film or episode ("versions"): a 4K Dolby Vision file and a
// 1080p one, say, as files of one title or as the same title in two libraries.
// Which one plays: the one you chose on this device, else the page's own
// biggest, as Plex does. (A TV that isn't being sent HDR still gets the 4K
// copy: the app's player then leaves Dolby Vision alone and the TV box
// converts the ordinary HDR picture, which looks right.)
import { Detail, fmtSize, Version } from "./api";

const HDR_NAMES: Record<string, string> = { dv: "Dolby Vision", "hdr10+": "HDR10+", hdr10: "HDR", hlg: "HLG" };

/** "4K Dolby Vision", "1080p"; the size when nothing else is known. */
export function versionLabel(v: Version) {
  return [v.res, HDR_NAMES[v.hdr || ""]].filter(Boolean).join(" ") || fmtSize(v.size);
}

/** Size, codec and, when copies come from more than one library, which library. */
export function versionDetail(v: Version, all: Version[]) {
  const libs = new Set(all.map((x) => x.library));
  const known = !!(v.res || HDR_NAMES[v.hdr || ""]);
  return [known ? fmtSize(v.size) : "", v.videoCodec?.toUpperCase(), libs.size > 1 ? v.library : ""].filter(Boolean).join(" · ");
}

const key = (itemId: number) => `plexodus.version.${itemId}`;

export function rememberVersion(itemId: number, fileId: number) {
  try {
    localStorage.setItem(key(itemId), String(fileId));
  } catch {
    // private mode: the choice lasts for this play only
  }
}

export interface Choice {
  version: Version;
  /** Why this one: you chose it, or it's the usual one. */
  why: "chosen" | "default";
}

/** Which copy to play; undefined when the title has just the one. */
export function chooseVersion(d: Pick<Detail, "id" | "versions">): Choice | undefined {
  const vs = d.versions || [];
  if (vs.length < 2) return undefined;
  let saved = 0;
  try {
    saved = Number(localStorage.getItem(key(d.id))) || 0;
  } catch {
    // no storage
  }
  const chosen = vs.find((v) => v.fileId === saved);
  if (chosen) return { version: chosen, why: "chosen" };
  // The list has this title's own files first, biggest first.
  return { version: vs[0], why: "default" };
}
