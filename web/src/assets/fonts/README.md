# Fonts

Subset (Latin, money signs, arrows) woff2 copies of the iOS app's fonts (`kwgn/kwgn/Resources/Fonts/`), made with
fonttools' `pyftsubset --flavor=woff2 --layout-features='*'`, so every variable axis and feature (tabular, lining
digits) survives:

- `fraunces.woff2`, `fraunces-italic.woff2`: Fraunces, variable (opsz, wght, SOFT, WONK). SIL Open Font License,
  `Fraunces-OFL.txt`.
- `borel.woff2`: Borel, the "kwgn" wordmark. SIL Open Font License, `Borel-OFL.txt`.
