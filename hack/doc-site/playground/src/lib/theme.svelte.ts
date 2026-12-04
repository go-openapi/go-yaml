// The app's light or dark theme. App.svelte puts resolved on data-theme, and tokens.css holds the
// values for each.
//
// "auto" follows the system through matchMedia here. A prefers-color-scheme block in tokens.css
// would need the dark values twice: once for the system and once for the reader's choice.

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
    // Storage is disabled: use auto, and do not remember the choice.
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

  // systemDark matters only under "auto". It is kept current anyway, so a switch back to auto shows
  // the system's present mode.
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

    // resolved returns light or dark, never auto: tokens.css has no auto theme.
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

    // cycle moves to the next choice, auto -> light -> dark -> auto. ThemeToggle calls it.
    cycle() {
      this.set(choice === 'auto' ? 'light' : choice === 'light' ? 'dark' : 'auto');
    },
  };
}

export type ThemeStore = ReturnType<typeof createTheme>;
