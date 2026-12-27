// Run before the stylesheet so a saved preference applies on the first paint.
try {
 const theme = localStorage.getItem('ezink-appearance');
 if (theme === 'light' || theme === 'dark') document.documentElement.dataset.theme = theme;
} catch {}
