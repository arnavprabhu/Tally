export type ThemePref = "system" | "light" | "dark";

export const THEME_KEY = "tally-theme";

/** Inline, render-blocking: pins data-theme on <html> before first paint. */
export const THEME_INIT_SCRIPT = `(function(){try{var t=localStorage.getItem("${THEME_KEY}");if(!t){var m=document.cookie.match(/(?:^|; )${THEME_KEY}=(light|dark)/);t=m&&m[1]}if(t==="light"||t==="dark")document.documentElement.setAttribute("data-theme",t)}catch(e){}})()`;
