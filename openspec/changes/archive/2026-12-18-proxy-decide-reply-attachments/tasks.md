## 1. Decide attachment proxy

- [x] 1.1 Add regression tests for upload size, receipt authorization, and framed Decide response headers.
- [x] 1.2 Pin Takk v1.7.1 and allow the two attachment routes with the upload-specific cap.
- [x] 1.3 Verify the existing revision comparison and redaction routes with Takk v1.7.1.
- [x] 1.4 Document the proxy and Takk limits, and record frontend parity.

## 2. Verification

- [x] 2.1 Run the embedded lifecycle test, the Decide browser suite with framed image paste in Chromium and WebKit, and `make pre-pr`.
- [x] 2.2 Archive this change with its base spec updates before opening the PR.
