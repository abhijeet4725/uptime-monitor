(function () {
  'use strict';

  const SVG_NS = 'http://www.w3.org/2000/svg';

  function initThemeToggle() {
    const themeBtn = document.getElementById('theme-toggle');
    const themeIcon = document.getElementById('theme-icon');
    if (!themeBtn || !themeIcon) return;

    function syncIcon() {
      const isDark = document.documentElement.classList.contains('dark');
      themeIcon.textContent = isDark ? 'light_mode' : 'dark_mode';
    }

    syncIcon();
    themeBtn.addEventListener('click', function () {
      const isDark = document.documentElement.classList.toggle('dark');
      try {
        localStorage.setItem('pw-theme', isDark ? 'dark' : 'light');
      } catch (e) {}
      syncIcon();
    });
  }

  async function apiRequest(path, options) {
    const res = await fetch(path, options);
    if (res.status === 204) return null;

    let data = null;
    const text = await res.text();
    if (text) {
      try {
        data = JSON.parse(text);
      } catch (e) {
        if (!res.ok) {
          const err = new Error('Request failed (' + res.status + ')');
          err.status = res.status;
          throw err;
        }
        throw new Error('Unexpected response format from server.');
      }
    }

    if (!res.ok) {
      const msg = data && typeof data.error === 'string' && data.error
        ? data.error
        : 'Request failed (' + res.status + ')';
      const err = new Error(msg);
      err.status = res.status;
      throw err;
    }
    return data;
  }

  function el(tag, attrs, children) {
    const node = document.createElement(tag);
    if (attrs) {
      Object.keys(attrs).forEach(function (key) {
        const val = attrs[key];
        if (val === null || val === undefined) return;
        if (key === 'className') {
          node.className = val;
        } else if (key === 'textContent') {
          node.textContent = val;
        } else {
          node.setAttribute(key, String(val));
        }
      });
    }
    if (children) {
      children.forEach(function (child) {
        if (child === null || child === undefined) return;
        if (typeof child === 'string') {
          node.appendChild(document.createTextNode(child));
        } else {
          node.appendChild(child);
        }
      });
    }
    return node;
  }

  function svgEl(tag, attrs) {
    const node = document.createElementNS(SVG_NS, tag);
    if (attrs) {
      Object.keys(attrs).forEach(function (key) {
        const val = attrs[key];
        if (val === null || val === undefined) return;
        node.setAttribute(key, String(val));
      });
    }
    return node;
  }

  function clear(node) {
    while (node.firstChild) {
      node.removeChild(node.firstChild);
    }
  }

  function createStatusBadge(status) {
    let wrapClass;
    let dotClass;
    let label;
    let id;
    let variant;

    if (status === 'up') {
      wrapClass = 'inline-flex items-center gap-gutter-xs px-gutter-sm py-gutter-xs rounded-full bg-light-up-container dark:bg-dark-up-container text-light-on-up-container dark:text-dark-on-up-container shrink-0';
      dotClass = 'w-2 h-2 rounded-full bg-light-up dark:bg-dark-up';
      label = 'Up';
      id = 'badge-up';
      variant = 'success';
    } else if (status === 'down') {
      wrapClass = 'inline-flex items-center gap-gutter-xs px-gutter-sm py-gutter-xs rounded-full bg-light-down-container dark:bg-dark-down-container text-light-on-down-container dark:text-dark-on-down-container shrink-0';
      dotClass = 'w-2 h-2 rounded-full bg-light-down dark:bg-dark-down';
      label = 'Down';
      id = 'badge-down';
      variant = 'error';
    } else {
      wrapClass = 'inline-flex items-center gap-gutter-xs px-gutter-sm py-gutter-xs rounded-full bg-light-surface-container dark:bg-dark-surface-container text-light-on-surface-variant dark:text-dark-on-surface-variant shrink-0';
      dotClass = 'w-2 h-2 rounded-full bg-light-outline dark:bg-dark-outline';
      label = 'Pending';
      id = 'badge-pending';
      variant = 'neutral';
    }

    return el('span', {
      'data-component-id': id,
      'data-component-type': 'badge',
      'data-component-variant': variant,
      role: 'status',
      className: wrapClass,
    }, [
      el('span', { className: dotClass, 'aria-hidden': 'true' }),
      el('span', { className: 'font-label text-label-sm uppercase', textContent: label }),
    ]);
  }

  function monitorStatus(latestCheck) {
    if (!latestCheck) return 'pending';
    return latestCheck.is_up ? 'up' : 'down';
  }

  function formatInterval(seconds) {
    if (!seconds || seconds <= 0) return '—';
    if (seconds >= 3600 && seconds % 3600 === 0) return (seconds / 3600) + 'h';
    if (seconds >= 60 && seconds % 60 === 0) return (seconds / 60) + 'm';
    return seconds + 's';
  }

  function formatTimestamp(iso) {
    if (!iso) return '—';
    const d = new Date(iso);
    if (Number.isNaN(d.getTime())) return '—';
    return d.toLocaleString(undefined, {
      month: 'short',
      day: '2-digit',
      hour: '2-digit',
      minute: '2-digit',
      second: '2-digit',
      hour12: false,
    });
  }

  function formatRelativeTime(iso) {
    if (!iso) return 'Never';
    const d = new Date(iso);
    if (Number.isNaN(d.getTime())) return '—';
    const diffSec = Math.max(0, Math.floor((Date.now() - d.getTime()) / 1000));
    if (diffSec < 10) return 'Just now';
    if (diffSec < 60) return diffSec + 's ago';
    const diffMin = Math.floor(diffSec / 60);
    if (diffMin < 60) return diffMin + 'm ago';
    const diffHr = Math.floor(diffMin / 60);
    if (diffHr < 24) return diffHr + 'h ago';
    const diffDay = Math.floor(diffHr / 24);
    return diffDay + 'd ago';
  }

  function formatCardResponse(check) {
    if (!check) return { text: '—', isError: false };
    if (!check.is_up && (check.status_code === undefined || check.status_code === null)) {
      const errText = (check.error || '').toLowerCase();
      if (errText.indexOf('timeout') !== -1 || errText.indexOf('deadline exceeded') !== -1) {
        return { text: 'Timeout', isError: true };
      }
      return { text: 'Error', isError: true };
    }
    return {
      text: check.response_time_ms + ' ms',
      isError: !check.is_up,
    };
  }

  function formatUptime(pct) {
    if (pct === null || pct === undefined) return '—';
    return pct.toFixed(2) + '%';
  }

  window.PulseWatch = {
    initThemeToggle: initThemeToggle,
    apiRequest: apiRequest,
    el: el,
    svgEl: svgEl,
    clear: clear,
    createStatusBadge: createStatusBadge,
    monitorStatus: monitorStatus,
    formatInterval: formatInterval,
    formatTimestamp: formatTimestamp,
    formatRelativeTime: formatRelativeTime,
    formatCardResponse: formatCardResponse,
    formatUptime: formatUptime,
  };
})();
