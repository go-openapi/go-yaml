// Theme choice, resolved to a concrete light or dark.
//
// "auto" is resolved here rather than in CSS so the stylesheet states each theme once. A
// prefers-color-scheme block would have to repeat the dark values - once for "the system says dark"
// and once for "you asked for dark" - and the two would drift.

export type ThemeChoice = 'auto' | 'light' | 'dark';
export type Theme = 'light' | 'dark';

const storageKey = 'yamlplay-theme';

function stored(): ThemeChoice {
  try {
    const saved = localStorage.getItem(storageKey);
    if (saved === 'light' || saved === 'dark' || saved === 'auto') {
      return saved;
    }
  } catch {
    // A page with storage disabled still gets a theme; it just does not remember one.
  }

  return 'auto';
}

function systemPrefersDark(): boolean {
  return typeof matchMedia === 'function' && matchMedia('(prefers-color-scheme: dark)').matches;
}

/** A page that hosts the app and sets its own light or dark mode. */
export type Site = {
  /** read returns the page's mode, or null on a page with none. */
  read(): Theme | null;
  /** watch calls changed each time the page may have switched mode. */
  watch(changed: () => void): void;
};

// The doc site's Relearn theme sets --BROWSER-theme to "dark" or "light" in each variant, and its
// variant switcher changes data-r-theme-variant on <html>. The app takes that mode and nothing else
// from the site: no colours, no fonts.
export const relearn: Site = {
  read() {
    if (typeof document === 'undefined') {
      return null;
    }
    const mode = getComputedStyle(document.documentElement).getPropertyValue('--BROWSER-theme').trim();

    return mode === 'dark' || mode === 'light' ? mode : null;
  },
  watch(changed) {
    if (typeof MutationObserver === 'undefined') {
      return;
    }
    new MutationObserver(changed).observe(document.documentElement, {
      attributes: true,
      attributeFilter: ['data-r-theme-variant'],
    });
  },
};

/**
 * createTheme returns the app's theme. On a page that sets its own mode, such as the doc site, the
 * theme follows the page and the reader cannot change it: followsSite is true. Elsewhere the reader
 * picks light, dark or auto, and the choice is saved in localStorage.
 */
export function createTheme(site: Site = relearn) {
  let siteMode = $state<Theme | null>(site.read());
  const followsSite = siteMode !== null;
  if (followsSite) {
    site.watch(() => {
      siteMode = site.read() ?? siteMode;
    });
  }

  let choice = $state<ThemeChoice>(stored());
  let systemDark = $state(systemPrefersDark());

  // Only meaningful while the choice is "auto", but subscribing unconditionally keeps systemDark
  // honest for the moment somebody switches back to it.
  if (typeof matchMedia === 'function') {
    matchMedia('(prefers-color-scheme: dark)')
      .addEventListener('change', (e) => { systemDark = e.matches; });
  }

  return {
    get choice() {
      return choice;
    },

    get followsSite() {
      return followsSite;
    },

    // resolved is what goes on data-theme: never "auto", because the stylesheet has no such theme.
    get resolved(): Theme {
      if (siteMode !== null) {
        return siteMode;
      }
      if (choice === 'auto') {
        return systemDark ? 'dark' : 'light';
      }

      return choice;
    },

    set(next: ThemeChoice) {
      choice = next;
      try {
        localStorage.setItem(storageKey, next);
      } catch {
        // See stored().
      }
    },

    // cycle is what the toolbar button does: the three states in the order somebody reaching for it
    // expects - away from whatever they are looking at, then back to following the system.
    cycle() {
      this.set(choice === 'auto' ? 'light' : choice === 'light' ? 'dark' : 'auto');
    },
  };
}

export type ThemeStore = ReturnType<typeof createTheme>;
