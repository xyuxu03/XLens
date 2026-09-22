<template>
  <div class="app-logo">
    <svg width="100%" height="100%" viewBox="0 0 48 48" xmlns="http://www.w3.org/2000/svg">
      <defs>
        <linearGradient id="xl-arc" x1="0" y1="1" x2="1" y2="0">
          <stop offset="0" stop-color="var(--logo-color-300)" />
          <stop offset="1" stop-color="var(--logo-color-600)" />
        </linearGradient>
        <linearGradient id="xl-x" x1="0" y1="0" x2="1" y2="1">
          <stop offset="0" stop-color="var(--logo-color-500)" />
          <stop offset="1" stop-color="var(--logo-color-700)" />
        </linearGradient>
      </defs>
      <!-- radar sweep: 3/4 ring, gap in the top-right quadrant -->
      <path
        d="M 40 24 A 16 16 0 1 1 24 8"
        fill="none"
        stroke="url(#xl-arc)"
        stroke-width="4.5"
        stroke-linecap="round"
      />
      <!-- sweep tip -->
      <circle cx="40" cy="24" r="3.4" fill="var(--logo-color-400)" />
      <!-- the X of XLens -->
      <path
        d="M 17.6 17.6 L 30.4 30.4 M 30.4 17.6 L 17.6 30.4"
        fill="none"
        stroke="url(#xl-x)"
        stroke-width="5.2"
        stroke-linecap="round"
      />
    </svg>
  </div>
</template>

<style scoped>
.app-logo {
  --logo-color-300: rgb(var(--primary-300-color));
  --logo-color-400: rgb(var(--primary-400-color));
  --logo-color-500: rgb(var(--primary-500-color));
  --logo-color-600: rgb(var(--primary-600-color));
  --logo-color-700: rgb(var(--primary-700-color));
}
</style>
