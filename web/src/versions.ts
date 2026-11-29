// Copies of a film or episode ("versions"): a 4K Dolby Vision file and a
// 1080p one, say, as files of one title or as the same title in two libraries.
// Which one plays: the one you chose on this device, else, on a TV that isn't
// showing HDR, the best copy that isn't HDR (the TV box would have to convert
// an HDR picture itself, and the colours suffer), else the page's own biggest.
import { Detail, fmtSize, Version } from "./api";
import { native } from "./native";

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

/** An HDR picture, or a 4K one nobody has looked inside yet (nearly always HDR). */
const likelyHdr = (v: Version) => (v.hdr ? v.hdr !== "sdr" : v.res === "4K");

let sdrDisplay: boolean | undefined;
/** The app says this TV isn't being sent HDR. Unknown (a browser, an older app) counts as fine. */
export function displayIsSdr() {
  if (sdrDisplay === undefined) {
    sdrDisplay = false;
    try {
      if (typeof native?.hdrTypes === "function") sdrDisplay = native.hdrTypes() === "";
    } catch {
      // stays false
    }
  }
  return sdrDisplay;
}

const key = (itemId: number) => `plexodus.version.${itemId}`;

export function rememberVersion(itemId: number, fileId: number) {
  try {
    localStorage.setItem(key(itemId), String(fileId));
  } catch {
    // private mode: the choice lasts for this play only
  }
}

const RES_ORDER = ["4K", "1080p", "720p", "SD", ""];

export interface Choice {
  version: Version;
  /** Why this one: you chose it, the TV isn't showing HDR, or it's the usual one. */
  why: "chosen" | "sdr" | "default";
}

/** Which copy to play; undefined when the title has just the one. */
export function chooseVersion(d: Pick<Detail, "id" | "versions">, sdr = displayIsSdr()): Choice | undefined {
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
  const usual = vs[0];
  if (sdr && likelyHdr(usual)) {
    const plain = vs.filter((v) => !likelyHdr(v));
    if (plain.length) {
      const rank = (v: Version) => RES_ORDER.indexOf(v.res || "");
      plain.sort((a, b) => rank(a) - rank(b) || b.size - a.size);
      return { version: plain[0], why: "sdr" };
    }
  }
  return { version: usual, why: "default" };
}
