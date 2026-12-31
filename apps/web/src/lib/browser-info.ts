type BrowserNavigator = Navigator & {
  userAgentData?: { brands?: readonly { brand: string }[]; platform?: string };
  brave?: { isBrave?: () => Promise<boolean> };
};

// Display hints for the open tab only. Do not request high-entropy device data.
export function currentBrowser() {
  const { userAgent: ua, userAgentData, maxTouchPoints, brave } = navigator as BrowserNavigator;
  const brands = new Set(userAgentData?.brands?.map(({ brand }) => brand));

  function browser() {
    // Chromium derivatives often include both Chrome and Safari tokens.
    if (brands.has("Brave") || typeof brave?.isBrave === "function") return "Brave";
    if (brands.has("Microsoft Edge") || /(?:Edg|EdgA|EdgiOS|Edge)\//.test(ua)) return "Edge";
    if (brands.has("Opera") || /(?:OPR|OPiOS|Opera)\//.test(ua)) return "Opera";
    if (brands.has("Vivaldi") || ua.includes("Vivaldi/")) return "Vivaldi";
    if (ua.includes("SamsungBrowser/")) return "Samsung Internet";
    if (/(?:Firefox|FxiOS)\//.test(ua)) return "Firefox";
    if (brands.has("Google Chrome")) return "Chrome";
    if (brands.has("Chromium") || ua.includes("Chromium/")) return "Chromium";
    if (/(?:Chrome|CriOS)\//.test(ua)) return "Chrome";
    if (ua.includes("Version/") && ua.includes("Safari/")) return "Safari";
  }

  function platform() {
    if (ua.includes("iPad") || (ua.includes("Macintosh") && maxTouchPoints > 1)) return "iPadOS";
    if (/iPhone|iPod/.test(ua)) return "iOS";
    const hint = userAgentData?.platform;
    if (hint === "Chrome OS") return "ChromeOS";
    if (hint && ["Windows", "macOS", "Android", "Linux", "ChromeOS"].includes(hint)) return hint;
    if (ua.includes("Android")) return "Android";
    if (ua.includes("Windows NT")) return "Windows";
    if (ua.includes("CrOS")) return "ChromeOS";
    if (/Macintosh|Mac OS X/.test(ua)) return "macOS";
    if (ua.includes("Linux")) return "Linux";
  }

  return { browser: browser(), platform: platform() };
}
