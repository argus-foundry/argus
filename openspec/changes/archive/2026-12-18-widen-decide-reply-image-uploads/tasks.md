## 1. Proxy and tests

- [x] 1.1 Cover successful 12 MiB uploads and proxy rejection above 26 MiB with and without a declared length.
- [x] 1.2 Use a screenshot larger than 2.5 MiB in the framed Decide suite and verify its receipt.
- [x] 1.3 Pin Takk v1.8.0 and apply the 26 MiB cap to the reply image upload route.

## 2. Verification

- [x] 2.1 Run the Decide browser suite in Chromium and WebKit and run `make pre-pr`.
- [x] 2.2 Apply the delta to the base spec and archive the change in the PR.
