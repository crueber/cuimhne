/* Progressive-enhancement OS-aware direct download links for Cuimhne's static site.
 * Falls back cleanly to GitHub Releases when JS is disabled or on mobile/unknown platforms.
 */
(function (global) {
  'use strict';

  var REPO = 'crueber/cuimhne';
  var RELEASES_LATEST_URL = 'https://github.com/' + REPO + '/releases/latest';
  var DOWNLOAD_PREFIX = 'https://github.com/' + REPO + '/releases/download/';
  var API_LATEST_URL = 'https://api.github.com/repos/' + REPO + '/releases/latest';

  var PLATFORMS = {
    macos: { key: 'macos', shortLabel: 'macOS', fullLabel: 'macOS (Apple Silicon)', suffix: 'macos-arm64.zip' },
    windows: { key: 'windows', shortLabel: 'Windows', fullLabel: 'Windows (amd64)', suffix: 'windows-amd64.zip' },
    linux: { key: 'linux', shortLabel: 'Linux', fullLabel: 'Linux (amd64)', suffix: 'linux-amd64.tar.gz' },
  };

  function detectPlatform(nav) {
    nav = nav || (typeof navigator !== 'undefined' ? navigator : {});
    var uaDataPlatform = (nav.userAgentData && nav.userAgentData.platform) || '';
    var platform = String(uaDataPlatform || nav.platform || '').toLowerCase();
    var ua = String(nav.userAgent || '').toLowerCase();

    // Exclude mobile browsers (iPhone/iPad/Android) so they go to the Releases page.
    if (/iphone|ipad|ipod|android/.test(ua)) {
      return null;
    }
    if (platform.indexOf('mac') !== -1 || ua.indexOf('mac os x') !== -1 || ua.indexOf('macintosh') !== -1) {
      return PLATFORMS.macos;
    }
    if (platform.indexOf('win') !== -1 || ua.indexOf('windows') !== -1) {
      return PLATFORMS.windows;
    }
    if (platform.indexOf('linux') !== -1 || ua.indexOf('linux') !== -1 || ua.indexOf('x11') !== -1) {
      return PLATFORMS.linux;
    }
    return null;
  }

  function isValidVersionTag(tag) {
    return typeof tag === 'string' && /^v\d+\.\d+\.\d+(?:-[0-9A-Za-z.-]+)?$/.test(tag.trim());
  }

  function buildAssetURL(tag, platformKey) {
    var spec = PLATFORMS[platformKey];
    if (!spec || !isValidVersionTag(tag)) return RELEASES_LATEST_URL;
    var cleanTag = tag.trim();
    return DOWNLOAD_PREFIX + encodeURIComponent(cleanTag) + '/cuimhne-' + encodeURIComponent(cleanTag) + '-' + spec.suffix;
  }

  function extractAssetMapFromRelease(release) {
    if (!release || !isValidVersionTag(release.tag_name) || !Array.isArray(release.assets)) {
      return null;
    }
    var tag = release.tag_name.trim();
    var urls = {};
    for (var i = 0; i < release.assets.length; i++) {
      var asset = release.assets[i];
      if (!asset || typeof asset.name !== 'string' || typeof asset.browser_download_url !== 'string') continue;
      if (asset.browser_download_url.indexOf(DOWNLOAD_PREFIX) !== 0) continue;
      var keys = Object.keys(PLATFORMS);
      for (var k = 0; k < keys.length; k++) {
        var key = keys[k];
        if (asset.name.slice(-PLATFORMS[key].suffix.length) === PLATFORMS[key].suffix) {
          urls[key] = asset.browser_download_url;
        }
      }
    }
    return { tag: tag, urls: urls };
  }

  function applyDownloadLinks(doc, nav, tag, assetURLs) {
    var detected = detectPlatform(nav);
    var version = isValidVersionTag(tag) ? tag.trim() : '';
    var resolveURL = function (platformKey) {
      if (assetURLs && assetURLs[platformKey]) return assetURLs[platformKey];
      return buildAssetURL(version, platformKey);
    };

    var ctas = doc.querySelectorAll('[data-download-cta]');
    for (var i = 0; i < ctas.length; i++) {
      var el = ctas[i];
      if (detected && (version || (assetURLs && assetURLs[detected.key]))) {
        el.setAttribute('href', resolveURL(detected.key));
        el.textContent = 'Download for ' + detected.shortLabel;
        el.setAttribute('title', 'Direct download for ' + detected.fullLabel + (version ? ' (' + version + ')' : ''));
      }
    }

    var navBtns = doc.querySelectorAll('[data-download-nav]');
    for (var n = 0; n < navBtns.length; n++) {
      if (detected && (version || (assetURLs && assetURLs[detected.key]))) {
        navBtns[n].setAttribute('href', resolveURL(detected.key));
        navBtns[n].setAttribute('title', 'Direct download for ' + detected.fullLabel + (version ? ' (' + version + ')' : ''));
      }
    }

    var releaseLinks = doc.querySelectorAll('[data-releases-link]');
    for (var r = 0; r < releaseLinks.length; r++) {
      releaseLinks[r].setAttribute('href', RELEASES_LATEST_URL);
      if (version) {
        releaseLinks[r].textContent = 'GitHub Releases (' + version + ' · all platforms & SHA-256 checksums)';
      }
    }

    var platformLinks = doc.querySelectorAll('[data-platform-download]');
    for (var p = 0; p < platformLinks.length; p++) {
      var pKey = platformLinks[p].getAttribute('data-platform-download');
      if (PLATFORMS[pKey] && (version || (assetURLs && assetURLs[pKey]))) {
        platformLinks[p].setAttribute('href', resolveURL(pKey));
      }
    }
  }

  function init() {
    if (typeof document === 'undefined' || !document.body) return;
    var bakedTag = document.body.getAttribute('data-latest-version') || '';
    applyDownloadLinks(document, navigator, bakedTag, null);

    if (typeof fetch !== 'function') return;
    fetch(API_LATEST_URL, { headers: { Accept: 'application/vnd.github+json' } })
      .then(function (resp) {
        if (!resp.ok) return null;
        return resp.json();
      })
      .then(function (data) {
        var parsed = extractAssetMapFromRelease(data);
        if (parsed) {
          applyDownloadLinks(document, navigator, parsed.tag, parsed.urls);
        }
      })
      .catch(function () {
        // Offline or GitHub API rate-limited: keep baked latest release direct links cleanly.
      });
  }

  global.CuimhneSiteDownload = {
    detectPlatform: detectPlatform,
    buildAssetURL: buildAssetURL,
    extractAssetMapFromRelease: extractAssetMapFromRelease,
    applyDownloadLinks: applyDownloadLinks,
  };

  if (typeof document !== 'undefined') {
    if (document.readyState === 'loading') {
      document.addEventListener('DOMContentLoaded', init);
    } else {
      init();
    }
  }
})(typeof window !== 'undefined' ? window : globalThis);
