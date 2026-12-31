(function () {
  'use strict';

  const SVG_NS = 'http://www.w3.org/2000/svg';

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
      wrapClass = 'inline-flex items-center gap-xs px-sm py-xs rounded bg-up-container text-on-up-container shrink-0';
      dotClass = 'w-2 h-2 rounded-full bg-up';
      label = 'Up';
      id = 'badge-up';
      variant = 'success';
    } else if (status === 'down') {
      wrapClass = 'inline-flex items-center gap-xs px-sm py-xs rounded bg-down-container text-on-down-container shrink-0';
      dotClass = 'w-2 h-2 rounded-full bg-down';
      label = 'Down';
      id = 'badge-down';
      variant = 'error';
    } else {
      wrapClass = 'inline-flex items-center gap-xs px-sm py-xs rounded bg-pending-container text-on-pending-container shrink-0';
      dotClass = 'w-2 h-2 rounded-full bg-pending';
      label = 'Not checked yet';
      id = 'badge-pending';
      variant = 'status';
    }

    return el('span', {
      'data-component-id': id,
      'data-component-type': 'badge',
      'data-component-variant': variant,
      role: 'status',
      className: wrapClass,
    }, [
      el('span', { className: dotClass, 'aria-hidden': 'true' }),
      el('span', { 'data-design-text-token': 'label-sm', className: 'font-label text-label-sm', textContent: label }),
    ]);
  }

  function monitorStatus(latestCheck) {
    if (!latestCheck) return 'pending';
    return latestCheck.is_up ? 'up' : 'down';
  }

  function formatInterval(seconds) {
    if (!seconds || seconds <= 0) return '—';
    return seconds + ' s';
  }

  function formatCount(n) {
    if (n === null || n === undefined || Number.isNaN(Number(n))) return '—';
    return Number(n).toLocaleString();
  }

  function formatMs(ms) {
    if (ms === null || ms === undefined || Number.isNaN(Number(ms))) return '—';
    return Number(ms).toLocaleString() + ' ms';
  }

  function formatUptime(pct) {
    if (pct === null || pct === undefined || Number.isNaN(Number(pct))) return '—';
    return Number(pct).toFixed(2) + '%';
  }

  function getLocalTimezone() {
    try {
      const parts = new Intl.DateTimeFormat(undefined, { timeZoneName: 'short' }).formatToParts(new Date());
      const tz = parts.find(function (p) { return p.type === 'timeZoneName'; });
      return tz ? tz.value : '';
    } catch (e) {
      return '';
    }
  }

  function formatLocalDateTime(iso) {
    if (!iso) return '—';
    const d = new Date(iso);
    if (Number.isNaN(d.getTime())) return '—';
    return d.toLocaleString(undefined, {
      year: 'numeric',
      month: 'short',
      day: '2-digit',
      hour: '2-digit',
      minute: '2-digit',
      second: '2-digit',
      hourCycle: 'h23',
      timeZoneName: 'short',
    });
  }

  function formatLocalTime(iso) {
    if (!iso) return '—';
    const d = new Date(iso);
    if (Number.isNaN(d.getTime())) return '—';
    return d.toLocaleTimeString(undefined, {
      hour: '2-digit',
      minute: '2-digit',
      second: '2-digit',
      hourCycle: 'h23',
      timeZoneName: 'short',
    });
  }

  function formatLocalShortTime(iso) {
    if (!iso) return '';
    const d = new Date(iso);
    if (Number.isNaN(d.getTime())) return '';
    return d.toLocaleTimeString(undefined, {
      hour: '2-digit',
      minute: '2-digit',
      hourCycle: 'h23',
    });
  }

  function formatRelativeTime(isoOrMs) {
    if (isoOrMs === null || isoOrMs === undefined || isoOrMs === '') return 'Never';
    const ts = typeof isoOrMs === 'number' ? isoOrMs : Date.parse(isoOrMs);
    if (Number.isNaN(ts)) return '—';
    const diffSec = Math.max(0, Math.floor((Date.now() - ts) / 1000));
    if (diffSec < 1) return '0s ago';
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
      text: formatMs(check.response_time_ms),
      isError: !check.is_up,
    };
  }

  function formatDuration(ms) {
    const totalSec = Math.max(0, Math.floor(ms / 1000));
    if (totalSec < 60) return totalSec + 's';
    const days = Math.floor(totalSec / 86400);
    const hours = Math.floor((totalSec % 86400) / 3600);
    const minutes = Math.floor((totalSec % 3600) / 60);
    const seconds = totalSec % 60;
    const pad = function (v) { return v < 10 ? '0' + v : String(v); };

    if (days > 0) return days + 'd ' + pad(hours) + 'h ' + pad(minutes) + 'm';
    if (hours > 0) return hours + 'h ' + pad(minutes) + 'm ' + pad(seconds) + 's';
    return minutes + 'm ' + pad(seconds) + 's';
  }

  function formatCheckError(check) {
    if (!check) return '—';
    const hasCode = check.status_code !== undefined && check.status_code !== null;
    const errText = check.error ? String(check.error) : '';
    if (hasCode && errText) {
      if (errText.indexOf(String(check.status_code)) !== -1) return errText;
      return check.status_code + ': ' + errText;
    }
    if (errText) return errText;
    if (hasCode && !check.is_up) return 'HTTP ' + check.status_code;
    return '—';
  }

  // Builds incidents from consecutive failed checks in an API checks array (newest first).
  function groupIncidents(checksNewestFirst) {
    if (!Array.isArray(checksNewestFirst) || checksNewestFirst.length === 0) return [];
    const series = checksNewestFirst.slice().reverse(); // oldest -> newest
    const incidents = [];
    let current = null;

    series.forEach(function (c, i) {
      if (!c.is_up) {
        if (!current) {
          current = {
            startTime: c.checked_at,
            lastFailedTime: c.checked_at,
            endTime: null,
            ongoing: true,
            startsAtOldest: i === 0,
            failedChecks: 1,
            error: formatCheckError(c),
          };
        } else {
          current.lastFailedTime = c.checked_at;
          current.failedChecks += 1;
          const nextErr = formatCheckError(c);
          if (nextErr !== '—') current.error = nextErr;
        }
      } else if (current) {
        current.ongoing = false;
        current.endTime = c.checked_at;
        incidents.push(current);
        current = null;
      }
    });

    if (current) {
      incidents.push(current);
    }

    const nowMs = Date.now();
    incidents.forEach(function (inc) {
      const startMs = Date.parse(inc.startTime);
      const endMs = inc.ongoing
        ? Math.max(nowMs, Date.parse(inc.lastFailedTime))
        : Date.parse(inc.endTime);
      inc.durationMs = (Number.isNaN(startMs) || Number.isNaN(endMs))
        ? 0
        : Math.max(0, endMs - startMs);
    });

    return incidents.reverse(); // newest incident first
  }

  function formatIncidentDuration(incident) {
    const dur = formatDuration(incident.durationMs);
    if (incident.ongoing) {
      return incident.startsAtOldest
        ? 'Ongoing (at least ' + dur + ')'
        : 'Ongoing (' + dur + ')';
    }
    return incident.startsAtOldest ? 'at least ' + dur : dur;
  }

  window.UptimeUI = {
    apiRequest: apiRequest,
    el: el,
    svgEl: svgEl,
    clear: clear,
    createStatusBadge: createStatusBadge,
    monitorStatus: monitorStatus,
    formatInterval: formatInterval,
    formatCount: formatCount,
    formatMs: formatMs,
    formatUptime: formatUptime,
    getLocalTimezone: getLocalTimezone,
    formatLocalDateTime: formatLocalDateTime,
    formatLocalTime: formatLocalTime,
    formatLocalShortTime: formatLocalShortTime,
    formatRelativeTime: formatRelativeTime,
    formatCardResponse: formatCardResponse,
    formatDuration: formatDuration,
    formatCheckError: formatCheckError,
    groupIncidents: groupIncidents,
    formatIncidentDuration: formatIncidentDuration,
  };
})();
