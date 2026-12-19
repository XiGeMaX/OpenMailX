import type { MailContentPolicy } from "./types";

export const MAIL_CONTENT_POLICY_SETTING = "mail.content_policy";
export const DEFAULT_MAIL_CONTENT_POLICY: MailContentPolicy = "block_remote";

const mailContentPolicies = new Set<MailContentPolicy>([
  "allow_all",
  "limit_trackers",
  "block_remote",
]);

export interface PreparedMailContent {
  html: string;
  remoteImages: number;
  trackers: number;
  blockedImages: number;
}

export function normalizeMailContentPolicy(value: unknown): MailContentPolicy {
  return typeof value === "string" && mailContentPolicies.has(value as MailContentPolicy)
    ? (value as MailContentPolicy)
    : DEFAULT_MAIL_CONTENT_POLICY;
}

export function prepareMailContent(
  markup: string,
  requestedPolicy: MailContentPolicy,
  blockedLabel: string,
): PreparedMailContent {
  const policy = normalizeMailContentPolicy(requestedPolicy);
  const template = document.createElement("template");
  template.innerHTML = markup;

  let remoteImages = 0;
  let trackers = 0;
  let blockedImages = 0;

  for (const image of template.content.querySelectorAll<HTMLImageElement>("img")) {
    const source = image.getAttribute("src")?.trim() ?? "";
    if (!isRemoteImageSource(source)) {
      image.remove();
      continue;
    }

    remoteImages += 1;
    const tracker = isLikelyTrackerImage(image, source);
    if (tracker) trackers += 1;

    if (policy === "block_remote") {
      blockedImages += 1;
      if (tracker) {
        image.remove();
      } else {
        image.replaceWith(blockedImagePlaceholder(document, image, blockedLabel));
      }
      continue;
    }

    if (policy === "limit_trackers" && tracker) {
      blockedImages += 1;
      image.remove();
      continue;
    }

    prepareAllowedImage(image);
  }

  return {
    html: template.innerHTML,
    remoteImages,
    trackers,
    blockedImages,
  };
}

function isRemoteImageSource(source: string): boolean {
  if (!source || source.length > 4096 || source.startsWith("//")) return false;
  try {
    const parsed = new URL(source);
    return (parsed.protocol === "http:" || parsed.protocol === "https:") && Boolean(parsed.hostname);
  } catch {
    return false;
  }
}

function isLikelyTrackerImage(image: HTMLImageElement, source: string): boolean {
  const width = numericDimension(image.getAttribute("width"));
  const height = numericDimension(image.getAttribute("height"));
  if ((width !== null && width <= 2) || (height !== null && height <= 2)) return true;

  let parsed: URL;
  try {
    parsed = new URL(source);
  } catch {
    return false;
  }

  const host = parsed.hostname.toLowerCase();
  const path = parsed.pathname.toLowerCase();

  if (
    host === "track.hubspot.com" ||
    host === "google-analytics.com" ||
    host === "www.google-analytics.com" ||
    host.endsWith(".doubleclick.net")
  ) {
    return true;
  }
  if (host.endsWith(".list-manage.com") && path.includes("/track/open")) return true;
  if (host.endsWith(".sendgrid.net") && path.includes("/wf/open")) return true;
  if (host.endsWith(".mandrillapp.com") && path.includes("/track/open")) return true;
  if (host.endsWith(".mailgun.org") && /^\/o\/[^/]+\.(?:gif|png)$/.test(path)) return true;
  if (/(^|\.)facebook\.com$/.test(host) && path === "/tr") return true;

  if (/\/(?:track|tracking)\/(?:open|pixel|beacon|event)(?:\.|$)/.test(path)) return true;
  if (/\/(?:pixel|beacon|open|__ptq)\.(?:gif|png)$/.test(path)) return true;

  const hostLooksLikeTracker = /(^|\.)(?:track|tracking|pixel|beacon|analytics|metrics)\./.test(host);
  const trackingQuery = Array.from(parsed.searchParams.keys()).some((key) =>
    /^(?:track|tracking|pixel|beacon|mkt_tok|_hsenc|_hsmi)$/i.test(key),
  );
  return trackingQuery && (hostLooksLikeTracker || !image.getAttribute("alt")?.trim());
}

function numericDimension(value: string | null): number | null {
  if (!value || !/^\d+(?:\.\d+)?$/.test(value.trim())) return null;
  const parsed = Number(value);
  return Number.isFinite(parsed) ? parsed : null;
}

function prepareAllowedImage(image: HTMLImageElement): void {
  for (const attribute of ["srcset", "sizes", "background", "ping"]) {
    image.removeAttribute(attribute);
  }
  image.setAttribute("loading", "lazy");
  image.setAttribute("decoding", "async");
  image.setAttribute("referrerpolicy", "no-referrer");
}

function blockedImagePlaceholder(
  ownerDocument: Document,
  image: HTMLImageElement,
  label: string,
): HTMLElement {
  const placeholder = ownerDocument.createElement("span");
  placeholder.className = "mail-remote-placeholder";
  placeholder.setAttribute("role", "img");
  placeholder.setAttribute("aria-label", label);
  placeholder.textContent = label;
  const alt = image.getAttribute("alt")?.trim();
  if (alt) placeholder.title = alt.slice(0, 160);
  return placeholder;
}
