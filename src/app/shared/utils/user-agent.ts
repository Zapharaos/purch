export interface DeviceInfo {
  browser: string;
  os: string;
}

/** Best-effort browser + OS extraction from a User-Agent string. */
export function parseUserAgent(ua: string | undefined): DeviceInfo {
  if (!ua) {
    return { browser: '', os: '' };
  }

  const browser = /Edg\//.test(ua)
    ? 'Edge'
    : /OPR\/|Opera/.test(ua)
      ? 'Opera'
      : /Chrome\//.test(ua)
        ? 'Chrome'
        : /Firefox\//.test(ua)
          ? 'Firefox'
          : /Safari\//.test(ua)
            ? 'Safari'
            : '';

  // iOS first: iPhone/iPad UAs also contain "like Mac OS X".
  const os = /iPhone|iPad|iPod/.test(ua)
    ? 'iOS'
    : /Windows/.test(ua)
      ? 'Windows'
      : /Android/.test(ua)
        ? 'Android'
        : /Mac OS X|Macintosh/.test(ua)
          ? 'macOS'
          : /Linux/.test(ua)
            ? 'Linux'
            : '';

  return { browser, os };
}
