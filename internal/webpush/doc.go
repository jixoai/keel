// Package webpush is the Web Push sender of change keel-notify-devices
// (#349 stage 3): RFC 8291 payload encryption, RFC 8292 VAPID authentication,
// the delivery-time endpoint policy, and the Pusher that fans one notification
// out to the recipient account's devices.
//
// It deliberately uses the standard library only (crypto/ecdh,
// crypto/hkdf, crypto/aes, crypto/cipher, crypto/ecdsa, crypto/elliptic for the
// curve name, net/http). The encryption path is pinned by the RFC 8291
// Appendix A test vector, so an accidental change to the derivation, the
// record header or the padding delimiter fails a unit test instead of failing
// silently at a push service.
//
// Boundaries:
//
//   - The private VAPID key lives in this package's memory only. It is never
//     persisted, logged, or returned by any API; the public-key route answers
//     the public key and the subject.
//   - A device's endpoint, p256dh and auth are capability material and appear
//     in no log line and no response. Errors name the device id, never the
//     URL or the keys.
//   - Every subscription endpoint is re-validated before each request and the
//     dialer validates the address it actually connects to, so a DNS rebind
//     between subscribe and delivery cannot reach an internal host. Redirects
//     are refused for the same reason.
//   - The sender never retries. The notification's single ClaimPush is the
//     at-most-once contract; a per-device retry ledger is a later change.
package webpush
