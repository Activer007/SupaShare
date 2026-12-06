.. _changelog:


Changelog
=========

Overview of all changes
-----------------------


Unreleased
^^^^^^^^^^


v2.20.1 (2026-12-06)
^^^^^^^^^^^^^^^^^^^^

* Wait for the persisted email subscription status before enabling the collection
  notification checkbox. Ignore late responses from previously opened links.
* Includes collection upload email notifications and self-service password
  changes from the 2.20.0 source update below.

v2.20.0 (2026-12-06; source update, not a published release)
^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^

Feature release of merged PRs #120--126 (2026-11-30--12-06); this is not a
GitHub Release, deployment or claim that all findings are resolved.

* Upload email notifications for file collections (off by default): verified
  notification addresses for all accounts, owner-only opt-in per collection,
  batched mails without file names, administrator switches and test mail, SMTP
  configured through ``GOKAPI_SMTP_*`` environment variables. Database schema:
  SQLite 25, Redis 17 (additive).
* Users can change their own password from the account menu (#120).
* Unified browser dialog replacement (#126): all native ``alert()`` error
  fallbacks now render as non-blocking error toasts, and all native
  ``confirm()`` destructive-action prompts render as Bootstrap confirmation
  modals, with lazy toast-container creation on pages lacking the element.

Upgrade notes: this source update migrates the database schema (SQLite 24 → 25,
Redis 16 → 17, additive). Stop old instances and back up configuration and
database before updating; migration adds notification tables/keys without
touching existing data. See
`2.20.0 upgrade notes <https://github.com/Activer007/SupaShare/blob/master/docs/releases/2.20.0.md>`__
for the full PR index, feature documentation and verification records.


v2.19.0 (2026-11-15; source update, not a published release)
^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^

Security rollup of merged PRs #114--119 (2026-11-14--15); this is not a GitHub
Release, deployment or claim that all findings are resolved.

* SEC-2026-010 / SEC-2026-014: Isolate async chunk assembly goroutines with top-level
  recover guard against unhandled panics and system crashes; return explicit HTTP 500
  on sync failures and safeguard SSE Flusher interface assertions.
* SEC-2026-011: Introduce multi-tiered connection limits on SSE upload status streams
  (maximum 10 connections per user, 500 globally) to prevent descriptor and goroutine
  resource exhaustion attacks.
* SEC-2026-012: Decouple API rate limiting from authenticated API callers to avoid
  artificial 1 QPS throttling on legitimate automation, and throttle unauthenticated
  flood traffic before database credential verification.
* SEC-2026-013: Harden File Request cascade deletion to prevent detached orphan files
  when active downloads delay immediate file deletion.
* SEC-2026-001--008: Resolve TOCTOU replace races, sanitize telemetry error logs to
  prevent API key exposure, restrict session cookie path scoping, and enforce secure
  forwarded proxy validation.

Upgrade notes: this source update requires no new database migration. Stop old
instances and back up configuration and database before updating. See
`2.19.0 upgrade notes <https://github.com/Activer007/SupaShare/blob/master/docs/releases/2.19.0.md>`__
for the full PR index and security verification records.


v2.18.0 (2026-11-14; source update, not a published release)
^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^

Security rollup of merged PRs #87--98 (2026-11-13--14); this is not a GitHub
Release, deployment or claim that all findings are resolved. Unmerged group E
upload reservation/slow-upload changes are excluded.

* Bound error/presign registries and ordinary API-key creation/name growth.
* Bind OIDC users to verified issuer/subject rather than email; preserve OAuth
  recheck deadlines through session rotation. Correlate login with one-use,
  browser-bound state transactions, host-prefixed cookies, S256 PKCE and nonce.
* Restrict File Request invitation credentials to owners and confine Internal
  users awaiting password changes to password change/logout. Normalize low-cost
  login failure paths without claiming constant-time responses.
* Persist rotation lineage so logout revokes successor sessions; require a
  browser-bound POST logout instead of GET.
* Protect CLI credential storage, directory archive boundaries and credentials
  on redirects. Keep browser decrypted downloads/key backups inside the local
  trust boundary.

Upgrade notes: existing sessions are revoked by the previously merged SQLite 21 /
Redis 13 upgrades. Existing OIDC accounts require explicit verified identity
binding, non-loopback OIDC requires HTTPS, and the provider must support S256
PKCE and nonce. Pending OIDC transactions are process-local; callbacks must reach
the same process. Stop old instances, back up configuration/database, and never
run an old binary against the upgraded session store. See
`2.18.0 upgrade notes <https://github.com/Activer007/SupaShare/blob/master/docs/releases/2.18.0.md>`__
for the PR index and linked migration runbooks. This version-only update adds no
new database migration and does not rotate API keys or publish artifacts.

v2.16.6 (2026-11-02; source update, not a published release)
^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^

* Highlight the upload area and show a release-to-upload prompt when files enter.
  Keep the feedback stable while moving across nested elements, and restore the
  normal state when files leave or are dropped. Respect reduced-motion settings
  while reusing the existing upload flow.

v2.16.5 (2026-11-02; source update, not a published release)
^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^

* Place the file workspace's quota summary on the left and upload rules on the
  right, with the drag-and-drop upload area below. Stack the panels on narrow
  screens while preserving collapsible rules and existing upload behavior.

v2.16.4 (2026-11-02; source update, not a published release)
^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^

* Enable file collection creation for newly created ordinary users by default.
  Explicitly disabled defaults, existing permissions and administrator revocations
  remain effective; old SQLite/Redis upgrades retain their previous opt-in grants.
* Reduce the default expiry of ordinary file shares from 14 to five days in the
  upload form and when API expiry is omitted. Preserve explicit expiry values,
  unlimited shares, saved browser preferences and existing file records.

v2.16.3 (2026-11-02; source update, not a published release)
^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^

* Adopt the selected blue/silver connection-S logo in the default SupaShare
  public and management headers. Ship the optimized image as an embedded asset
  with accessible alternative text; custom public names keep their text.
* Use its matching S symbol as the default browser icon and version header
  icon URLs to refresh caches. Preserve custom favicon overrides.
* Archive the selected logo sources and preparation details. The comparison
  preview script and alternate concepts are not application dependencies.

v2.16.2 (2026-11-02; source update, not a published release)
^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^

* Expand the login illustration catalog from 21 to 28 entries with seven
  user-provided images. Archive the original PNGs and their provenance, and
  ship only optimized, versioned WebP resources in the embedded application.
  Keep the existing selection, retry, fallback and narrow-window behavior.
* Ignore the repository-root temporary image intake directory to prevent
  accidental staging; keep original artwork in its documented archive.

v2.16.1 (2026-11-02; source update, not a published release)
^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^

* Redesign local login with a charcoal panel and bilingual tagline. Select one
  local illustration per page load, retain it after failed login when storage
  permits, and fall back safely on resource failure. Expand the catalog to 21
  optimized WebP images: four original, nine selected mechanical/abstract and
  eight user-provided data-flow illustrations. See :doc:`login-artwork`.
* Increase desktop login side gutters from 48 to 72 CSS pixels and compact the
  vertical layout in shorter windows so footer notes remain visible. Longer
  content and error states continue to scroll without covering the form.
* Show only the major version in public-page product credits (SupaShare V2),
  while authenticated management pages retain the full version.
* Align credential copy controls and the password visibility control.
* Make Chinese the default README, keep the English overview linked, restore
  the cover and refresh the bilingual screenshots with documented provenance.

v2.16.0 (2026-10-31)
^^^^^^^^^^^^^^^^^^^^

* Create, view, copy and revoke a delivery list containing 2–20 existing ordinary
  shares, including successful collection conversions. Recipients open one public
  link and download each item through its existing password, expiry and download
  allowance checks. Revoking the list does not revoke previously obtained file
  links. Lists do not copy blobs or consume additional file quota; E2E files are
  excluded. SQLite schema 19 and Redis schema 11 persist lists across restarts.
* Show collection status (expired, full, temporarily full with in-flight uploads,
  or accepting files), manual refresh and server-calibrated update times. While
  the management page is visible, check every 60 seconds for newly received file
  IDs; also check on returning to the tab. This is a current-page reminder, not
  offline notification or cross-device unread tracking. Keep selections, batch
  results and delivery forms when new files arrive.
* Add an authenticated, consistent read-only summary of the current user's
  logical file count and bytes with effective limits and a server timestamp.
  Administrators also see only themselves. SQLite and Redis reads validate the
  ledger and metadata together, use bounded waits/retries and fail unavailable
  without returning misleading zero values. No new quota schema or admission
  policy is introduced.
* Display personal logical quota in the file workspace and collection management,
  refreshing after confirmed uploads and completed sharing batches. Preserve and
  mark old values as stale on failure. Multiple shares of the same content count
  separately; pending deletion may still count. No remaining capacity, reservation
  or instance total is inferred, and the displayed usage does not promise admission.
* Publish Linux amd64 and arm64 server binaries with SHA256 checksums. Docker
  remains a source build from this repository; no upstream registry publication
  is enabled. See the update guide for stopped-service backups and snapshot rollback.


v2.15.1 (source update; not a published release)
^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^

* Distinguish running, fully successful, partly successful and failed sharing
  operations; show copying progress and retain manual copying after failure.
* Use safe sharing error categories instead of raw service diagnostics. Explain
  the logical quota needed for each new share without estimating unused capacity
  from the browser's file list.


v2.15.0 (source update; not a published release)
^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^

* Select collected files and create ordinary shares in sequence. Keep successful
  results when another file fails, retry without duplicating those shares, and
  copy filenames and links together.
* Select existing ordinary files and copy their current public links together,
  preserving encryption link information. Offer multiline manual copying when
  the clipboard is unavailable. No new batch API or database format is needed.


v2.14.0 (source update; not a published release)
^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^

* Turn a collected file into an independent ordinary share from its management
  row, with a copyable link and recoverable error feedback in English and Chinese.
* Reuse the stored content and existing quota transaction. Preserve the original
  collection file, download allowance, password and encryption; the new share
  inherits its current rules and remains available after the collection is deleted.


v2.13.1 (source update; not a published release)
^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^

* Stabilize deletion lifecycle regression tests with checked completion waits,
  isolated shared-blob fixtures, and explicit cancellation/recovery contracts.
* Initialize ordinary users' file collection limits before listing requests,
  so the first collection can be created when the visible list is empty.
  Preserve administrator exemptions and server-side quota checks.
* Abort interrupted local/S3 downloads and failed ZIP streams without appending
  error text or finalizing a failed archive. Check known payload lengths and
  propagate cancellation to S3 reads; retain successful empty-file, range and
  conditional-response behavior and existing download-attempt accounting.
* Synchronize application, API, Swagger, footer and generated asset versions.


v2.13.0 (source update; not a published release)
^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^

* Default new file collections to five days and one download per collected file.
  Accept integer allowances from 1 through 10; preserve legacy unlimited policies
  and existing files when changing a collection's future-upload settings.
* Count ordinary users' management downloads, including every collection member
  of a ZIP. Administrators and super administrators retain their allowances.
  Recheck the actual consumer's current role and file permissions.
* Protect the last allowance against concurrent downloads and reject invalid
  ranges, missing/truncated local files and unsupported encrypted ZIP members
  before charging. Preserve ZIP format for single-member archive requests.
* Provide a fixed two-minute browser/account-bound retry window for management
  collection downloads, with current authority and file-state checks. Keep
  active transfers and their retry window protected from expiry cleanup.
* Use short collection URLs with 22-character, 128-bit random credentials while
  retaining old links and credentials. Resolve upload resources and API requests
  correctly on short routes and deployments under a subdirectory.
* Show upload time beside file size, with the browser's local UTC offset and
  missing-date fallback, on ordinary and encrypted public download pages.
* Keep exhausted files out of Download All after editing collection settings,
  and update remaining allowances through collection-specific download events.
* Upgrade SQLite to schema 18 with legacy-compatible download-policy defaults;
  preserve policies during SQLite/Redis migration. Synchronize application,
  footer, API and generated static-resource version metadata.


v2.12.0 (source update; not a published release)
^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^

* Unify the desktop interface around top navigation, charcoal surfaces, blue
  actions, labelled forms, keyboard focus and a shared footer. Retain English
  and Chinese, configuration-based branding and the desktop-access policy.
* Compact the file upload area and rule summary; keep the full searchable table
  and align dynamically uploaded/decrypted rows with server-rendered files.
* Refresh file collection, public upload, user/API administration and status
  pages. Keep credential handoff and clearing, explicit permission saves and
  cancellable dangerous actions.
* Refresh login, password, error, download and E2E screens. Report asynchronous
  initialization/transfer failures without false completion. Await key-backup
  writes and allow retry after failure.
* Restyle the independent installation/reconfiguration wizard, retaining all
  configuration branches. Inline validation stays visible on smaller desktops;
  long forms scroll while navigation and footer actions remain reachable.
* This source version also contains separately delivered storage reclamation,
  download cancellation, MIME-sniffing fixes and response security policies
  documented in the advanced guide. Follow the existing stopped-service
  backup and rollback guidance in ``docs/security/ADR-025-OLD-CONTENT-RECLAMATION.md``;
  the UI changes themselves do not introduce a data/configuration migration.


v2.11.0 (2026-10-29)
^^^^^^^^^^^^^^^^^^^^

* Automatically generate a temporary password when an administrator creates an
  internal-login user, and require a password change after their first browser login.
* Show a reusable account handoff panel with username, temporary password and
  the configured login URL. Copy the complete message or individual fields,
  reveal/hide the password, or select multiline text when clipboard access is
  unavailable. Generated password resets use the same panel.
* Clear temporary credentials when the panel closes and return them only in
  authorized, non-cacheable creation or regeneration responses. OIDC/header
  account provisioning and ordinary user serialization remain unchanged.
* Include English/Chinese text, stronger temporary passwords and single-process
  duplicate-name creation protection. No database or configuration format
  migration is required.


v2.10.0 (fork version baseline)
^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^

* Start the independent Activer007/SupaShare version line at 2.10.0 to distinguish
  this fork from upstream. The previous development identifier was 2.2.5-dev.
* Includes the recent Chinese/English interface, configuration-based branding,
  desktop UI improvements and shared-footer software version display.
* Synchronize the application, footer and API version metadata. This version
  change does not alter configuration or database schema versions.
* Rename the maintained software and repository to SupaShare, with new default
  branding, server/CLI build names, a compact two-row footer and top-right
  management navigation. Preserve legacy deployment identifiers and custom UI settings.
* Improve the desktop upload workspace, keyboard actions, clipboard failure
  feedback, permission editing and recoverable form submissions.
* Include the preceding scoped hardening of setup access, sessions, trusted
  proxy handling and upload authorization/resource accounting. Add bounded
  startup recovery for proven private upload state and an operator runbook
  for uncertain states. See the security records for tested scope and deferred work;
  this is not a claim that every security or recovery task is complete.


Inherited Gokapi history
------------------------

The entries below describe releases inherited from Gokapi, not releases
published by SupaShare. Historical issue and pull-request numbers do not
identify SupaShare issues. SupaShare's independent version line starts above
at 2.10.0; repository renaming does not publish new release artifacts.


v2.2.4 (2026-03-10)
^^^^^^^^^^^^^^^^^^^

⚠️ **This update contains important security fixes. We recommend all users to update to this version.**

Changelog
"""""""""

* Fixed three vulnerabilities with moderate severity
* Added tooltips for user and API permissions
* Added username badge to UI
* Delete generated chunks earlier on error
* Updated to Go1.26.1
* Other minor bugs fixed



**Full Changelog**: https://github.com/Activer007/SupaShare/compare/v2.2.3...v2.2.4


v2.2.3 (2026-03-04)
^^^^^^^^^^^^^^^^^^^

⚠️ **This update contains important security fixes. We recommend all users to update to this version, especially if more than one user is registered at your Gokapi instance.**

Changelog
"""""""""

* Fixed one vulnerability with high severity and four with moderate severity
* Fixed severe bug that deleted all files if a user with a file request was manually deleted from the database `#373 <https://github.com/Activer007/SupaShare/issues/373>`__
* Add ``GOKAPI_AWS_PROXY_DOWNLOAD`` environment variable by @Nerahikada `#372 <https://github.com/Activer007/SupaShare/issues/372>`__
* Added ``DISABLE_API_MENU`` env to hide API menu and disable generation of new API keys for non-admin users `#377 <https://github.com/Activer007/SupaShare/issues/377>`__
* Fixed S3 environment variables not being applied during initial setup by @Nerahikada `#370 <https://github.com/Activer007/SupaShare/issues/370>`__
* Fixed ``MinPasswordLength`` in reconfiguration setup view by @Nerahikada `#371 <https://github.com/Activer007/SupaShare/issues/371>`__
* Fixed OIDC bug which prevented error check `#369 <https://github.com/Activer007/SupaShare/issues/369>`__
* Fixed API download / download button always proxying AWS files `#375 <https://github.com/Activer007/SupaShare/issues/375>`__
* Better error handling for setup CORS check
* Added better rate limiting
* Replace space with underscore instead of url escaping it
* More minor changes and fixes
* Changed to Go1.26

* Gokapi-cli: Fixed logout not working, fixed upload not working `#363 <https://github.com/Activer007/SupaShare/issues/363>`__
* Gokapi-cli: Fixed download and add E2E download support by @Upellift99 `#365 <https://github.com/Activer007/SupaShare/issues/365>`__


Breaking Changes
""""""""""""""""

* SVG images cannot be hotlinked anymore and old hotlinks to SVG images will be removed on startup

Fixed CVEs
""""""""""

* Stored XSS in SVG Hotlinks `GHSA-3c22-5j5m-4jq7 <https://github.com/advisories/GHSA-3c22-5j5m-4jq7>`__ (high)
* Privilege escalation with auth token  `GHSA-m2hx-wjxc-9fp4 <https://github.com/advisories/GHSA-m2hx-wjxc-9fp4>`__ (moderate)
* Incomplete API-key permission revocation on user rank demotion `GHSA-q658-hfpg-35qc <https://github.com/advisories/GHSA-q658-hfpg-35qc>`__  (moderate)
* CSRF in Login Endpoint `GHSA-hcff-qv74-7hr4 <https://github.com/advisories/GHSA-hcff-qv74-7hr4>`__ (moderate)
* Data Leak in Upload Status Stream `GHSA-c36c-7pc2-f2ph <https://github.com/advisories/GHSA-c36c-7pc2-f2ph>`__ (moderate)

New Contributors
""""""""""""""""

* @Upellift99 made their first contribution in `#365 <https://github.com/Activer007/SupaShare/pull/365>`__
* @anlar made their first contribution in `#366 <https://github.com/Activer007/SupaShare/pull/366>`__
* @Nerahikada made their first contribution in `#370 <https://github.com/Activer007/SupaShare/pull/370>`__

**Full Changelog**: https://github.com/Activer007/SupaShare/compare/v2.2.2...v2.2.3


v2.2.2 (2026-01-31)
^^^^^^^^^^^^^^^^^^^

Changelog
"""""""""

* Fixed broken end-to-end encryption - files were uploaded in plain-text since v2.2.0. Affected files were not displayed as encrypted. If your file had the "encrypted" tag in the download view, it was fully end-to-end encrypted.
* Added option to add CIDR for trusted proxies (e.g. ``10.0.0.0/24``)
* Docker subnets are automatically configured as trusted proxies. If this is not secure for your environment, set ``GOKAPI_DISABLE_DOCKER_TRUSTED_PROXY`` to true.
* Fixed caching issues with previous version

Updating
""""""""

Please make sure to read the release notes for `v2.2.1 <https://github.com/Activer007/SupaShare/releases/tag/v2.2.1>`__ and ` v2.2.0 <https://github.com/Activer007/SupaShare/releases/tag/v2.2.0>`__, as they contain important changes!

Full Changelog: https://github.com/Activer007/SupaShare/compare/v2.2.1...v2.2.2


v2.2.1 (2026-01-30)
^^^^^^^^^^^^^^^^^^^

Changelog
"""""""""

* Fixed File Requests not working, when ``GOKAPI_LENGTH_ID`` > 15 `#353 <https://github.com/Activer007/SupaShare/issues/353>`__
* Better rate limiting for invalid logins or IDs
* Better IP parsing
* Fixed ``gokapi-cli`` flag parsing for ``--output-path``
* Fixed multiple incorrect parameters in API documentation



Updating
""""""""

If your reverse proxy does not connect from ``127.0.0.1``, add its IP address to the ``GOKAPI_TRUSTED_PROXIES`` environment variable (comma-separated if there are multiple).

If Gokapi is running behind Cloudflare, make sure to set the ``GOKAPI_USE_CLOUDFLARE`` environment variable to true.


**Full Changelog**: https://github.com/Activer007/SupaShare/compare/v2.2.0...v2.2.1


v2.2.0 (2026-01-28)
^^^^^^^^^^^^^^^^^^^

We are proud to release v2.2.0, one of our biggest updates so far with 15,000 lines of code changed!
This update contains the File Request feature, where a user can now generate a URL that lets external parties upload files to the server, visible only to the requester.
Also a lot of UI elements have been updated to look more modern and a new status page has been created with the most important server stats.
Although there was a lot of testing, with so many changes it is possible, that some bugs are included in this version. If you find any, please open an issue here on Github!


Changelog
"""""""""

* File Requests has been added, where you can request a file upload from other people
* Log Viewer has gotten a big overhaul and displays many other stats now
* It is now possible to use a custom favicon 
* Short-lived tokens are used instead of user API keys to improve security
* Browser timezone is used instead of server timezone for UI
* Added env variable to set a minimum password length @masterbender 
* Downloads can be made from the UI without increasing the download counter
* gokapi-cli now supports downloads
* Add deprecation alerts @spaghetti-coder
* Gokapi now checks if enough free space is available, and otherwise rejects a new upload
* A lot of UI improvements
* Many small fixes and improvements


Updating
""""""""

By default, new users are not allowed to create file requests. If you want to have all your old users gain that permission, set the environment variable ``GOKAPI_GUEST_UPLOAD_BY_DEFAULT`` to ``true`` before updating your instance.

Breaking Changes
""""""""""""""""

* ``DOCKER_NONROOT`` has been deprecated in favour of ``docker --user``. See `documentation <https://gokapi.readthedocs.io/en/latest/setup.html#migration-from-docker-nonroot-to-docker-user>`__ on how to migrate
* API output for FileList has slightly changed
* Chunks must be at least 5MB in size, except the last chunk
* To delete logs, the user has to be an admin now


**Full Changelog**: https://github.com/Activer007/SupaShare/compare/v2.1.0...v2.2.0


v2.1.0 (2025-08-29)
^^^^^^^^^^^^^^^^^^^

Changelog
"""""""""

* Added a CLI tool that supports e2e encrypted uploads and folder uploads, see `documentation <https://gokapi.readthedocs.io/en/stable/advanced.html#cli-tool>`__ for installation and usage `#280 <https://github.com/Activer007/SupaShare/issues/280>`__
* Upgraded to Go 1.25 which might result in better performance on some systems
* Added docker-compose file
* Fixed crash after uploading an e2e encrypted file, forcing the user to refresh the webpage before uploading a new file `#283 <https://github.com/Activer007/SupaShare/issues/283>`__
* Fixed a bug where files with non-latin characters were not downloadable from AWS `#302 <https://github.com/Activer007/SupaShare/issues/302>`__
* Fixed a bug where e2e encrypted files with non-latin characters had a corrupted filename after downloading `#300 <https://github.com/Activer007/SupaShare/issues/300>`__
* Fixed bug where file was deleted after uploading through API if not supplying ``allowedDownloads`` or ``expiryDays`` in ``ChunkComplete`` `#282 <https://github.com/Activer007/SupaShare/issues/282>`__
* Fixed error message when username was less than 4 characters long `#268 <https://github.com/Activer007/SupaShare/issues/268>`__
* Fixed incorrect mouse pointer on share menu `#275 <https://github.com/Activer007/SupaShare/issues/275>`__
* Parallel uploads are now disabled, due to browser limit of 6 connections with HTTP1.1

**Full Changelog**: https://github.com/Activer007/SupaShare/compare/v2.0.1...v2.1.0


v2.0.1 (2025-06-08)
^^^^^^^^^^^^^^^^^^^

Changelog
"""""""""

* Fixed uploads failing for files with non-ASCII filenames `#269 <https://github.com/Activer007/SupaShare/issues/269>`__
* Fixed API documentation for API call ``/chunk/complete``
* Fixed rare edge case, where a file with a cancelled deletion was still deleted
* Filenames can now be base64-encoded in API call ``/chunk/complete``
* Added docker-compose file @SemvdH 


Upgrading
"""""""""

If you are upgrading from an older version than v2.0.0, please make sure to read the `v.2.0.0 upgrade notes <https://github.com/Activer007/SupaShare/releases/tag/v2.0.0>`__ first.

**Full Changelog**: https://github.com/Activer007/SupaShare/compare/v2.0.0...v2.0.1


v2.0.0 (2025-05-31)
^^^^^^^^^^^^^^^^^^^

.. warning::
     Make sure that you have a backup of all data. It is not possible to downgrade afterwards. 

This release adds user management and granular permission control. Some breaking changes are introduced, please make sure to read the section *Upgrading*. 


Security
""""""""

This releases fixes two XSS vulnerabilities (`GHSA-95rc-wc32-gm53 <https://github.com/advisories/GHSA-95rc-wc32-gm53>`__ and `GHSA-4xg4-54hm-9j77 <https://github.com/advisories/GHSA-4xg4-54hm-9j77>`__). The vulnerabilities let authorised users execute Javascript with passive interaction - if you are using Gokapi as a single user, this does not impact you, otherwise we recommend updating your instance to v2.0.0.

Changelog
"""""""""

* Added support for multiple different users with granular permissions
* Added API endpoints to manage users
* Added API endpoint to delete logs, added more logging, added filtering and deletion of logs in UI
* Added feature to restore a deleted file from the UI (has to be restored within 5 seconds)
* Added API endpoint for restoring a file with a pending delete
* Added experimental hotlinking for videos with env var ``GOKAPI_ENABLE_HOTLINK_VIDEOS``
* Added a share button for mobile users and a button to share a URL via email
* Improved the UI
* Changed ``GOKAPI_LENGTH_ID``  to be non-permanent, added ``GOKAPI_LENGTH_HOTLINK_ID`` to change hotlink ID length `#251 <https://github.com/Activer007/SupaShare/issues/251>`__
* Changed hotlink URLs to be shorter (`#253 <https://github.com/Activer007/SupaShare/issues/253>`__) @lenisko
* Changed headers for cache control to stop unwanted caching with cloudflare `#209 <https://github.com/Activer007/SupaShare/issues/209>`__
* Fixed email scope not being submitted `#234 <https://github.com/Activer007/SupaShare/issues/234>`__, fix always being redirected after successful OIDC login
* Fixed DuplicateFile setting hotlink on wrong file object (`#246 <https://github.com/Activer007/SupaShare/issues/246>`__)
* Fixed bug where picture files where not uploaded at all when encryption and cloud storage was active as well as ``SaveToLocal`` `#247 <https://github.com/Activer007/SupaShare/issues/247>`__
* Many other fixes and minor improvements @nilicule 

Upgrading
"""""""""

Upgrade path: **Requires v1.9.6 as base**, ``config.json`` must be writable

Upgrading when using OAuth2/OIDC authentication:
''''''''''''''''''''''''''''''''''''''''''''''''

 - A valid email must now be set for all users in the authentication backend
 - Authentication is now only done by email and can be restricted by user groups
 - Set the env variable ``GOKAPI_ADMIN_USER`` containing the email address of the super admin when upgrading 

Upgrading when using Header authentication
''''''''''''''''''''''''''''''''''''''''''

* If restricting the users by username, make sure that you remove any wildcards (*) for usernames in the setup before upgrading.
* Set the env variable ``GOKAPI_ADMIN_USER`` containing the email address of the super admin when upgrading

Upgrading when using no authentication
''''''''''''''''''''''''''''''''''''''

* If you are restricting access with a proxy, make sure that you block the following urls:

  * /admin
  * /apiKeys
  * /changePassword
  * /e2eInfo
  * /e2eSetup
  * /logs
  * /uploadChunk
  * /uploadStatus
  * /users
 

Upgrading when using custom templates or static content
'''''''''''''''''''''''''''''''''''''''''''''''''''''''

The previous way of replacing content has been removed and is now replaced with additive CSS and JS. If you want to change the layout (e.g. add your company logo or add/disable certain features), follow these steps:

1. Create a new folder named custom where your executable is. When using Docker, mount a new folder to /``app/custom/``. Any file in this directory will be publicly available in the sub-URL ``/custom/``.
2. To have custom CSS included, create a file in the folder named ``custom.css``. The CSS will be applied to all pages.
3. To have custom JavaScript included, create the file ``public.js`` for all public pages and/or ``admin.js`` for all admin-related pages. Please note that the ``admin.js`` will be readable to all users.
4. In order to prevent caching issues, you can version your files by creating the file ``version.txt`` with a version number.
5. Restart the server. If the folders exist, the server will now add the local files.

Optional: If you require further changes or want to embedded the changes permanently, you can clone the source code and then modify the templates in ``internal/webserver/web/templates``. Afterwards run ``make`` to build a new binary with these changes.

Breaking Changes
""""""""""""""""

Since v1.9 there have been a lot of changes to the API, please take note if you are using the API:

* A valid API key is now always required, API authentication by session is not possible anymore
* ``/chunk/complete`` and ``/files/duplicate`` now expect the parameters as header, instead of encoded url form
* Parameter ``apiKeyToModify`` has been renamed to ``targetKey`` for ``/auth/modify``, ``/auth/delete`` and ``/auth/friendlyname``
* If a user, api key or file is not found, but a plausible ID was submitted, error 404 instead of 400 is returned now
* Before v2.0, if a boolean parameter was required, it was always false if anything else then "true" was sent, now it raises an error if any other value than 1, t, true, 0, f, or false is supplied
* Some API calls might be restricted by user permissions now, consult the API documentation for more information
* API keys now have a public ID as well, which can also be used for ``/auth/modify``, ``/auth/delete`` and ``/auth/friendlyname`` as ``targetKey`` instead of the private ID
* When uploading a file through the API, defaults of 14 days, max 1 download and no password will be used, unless the respective parameters were passed. In v1.9, the previous values were used.


💙 **A huge thank you** to all our users, bug reporters, and contributors who made this release possible!

**Full Changelog**: https://github.com/Activer007/SupaShare/compare/v1.9.6...v2.0.0


v1.9.6 (2024-12-18)
^^^^^^^^^^^^^^^^^^^

Changelog
"""""""""

* Add API call and GUI option to replace content of files (can be disabled with the env variable ``GOKAPI_DISABLE_REPLACE``) `#128 <https://github.com/Activer007/SupaShare/issues/128>`__
* Display error if encrypted download fails due to invalid SSL or CORS
* Better error handling for AWS setup check
* Fixed upload defaults being deleted when resetting e2e key
* Update download count in real time `#206 <https://github.com/Activer007/SupaShare/issues/206>`__
* Fixed race condition that could lead to crash
* Change download count atomically to prevent race condition
* Renamed "Access Restriction" to indicate that authentication is disababled
* Make upload non blocking (`#224 <https://github.com/Activer007/SupaShare/issues/224>`__), to prevent timouts after uploading large files
* Added API call ``/files/list/{id}``
* Better handling for E2E errors
* Other minor changes

Breaking Changes
""""""""""""""""

* **API:** API now returns 404 on invalid file IDs

**Full Changelog**: https://github.com/Activer007/SupaShare/compare/v1.9.5...v1.9.6


v1.9.5 (2024-12-08)
^^^^^^^^^^^^^^^^^^^

Changelog
"""""""""

* Fixed a crash caused by an incorrectly upgraded database version `#215 <https://github.com/Activer007/SupaShare/issues/215>`__, `#216 <https://github.com/Activer007/SupaShare/issues/216>`__

**Full Changelog**: https://github.com/Activer007/SupaShare/compare/v1.9.4...v1.9.5


v1.9.3 (2024-12-07)
^^^^^^^^^^^^^^^^^^^

Changelog
"""""""""

* Fixed editing of API permissions or existing files not working, when using external authentication `#210 <https://github.com/Activer007/SupaShare/issues/210>`__
* Fixed not showing an error message if file is larger than allowed file size `#213 <https://github.com/Activer007/SupaShare/issues/213>`__
* Upload defaults are now saved locally instead of server-side `#196 <https://github.com/Activer007/SupaShare/issues/196>`__
* Internal API key is now used for all API actions on the GUI
* Added API endpoint ``/auth/delete`` to delete API key
* Added parameter in ``/auth/create`` to include basic permissions
* Added warning in docker container, if data or config volume are not mounted
* Minor changes

Breaking Changes
""""""""""""""""

* **API:** Session authentication has been removed, an API key is now required
* **API:** When not adding a parameter for maximum downloads or expiry, the default values of 1 download or 14 days are used instead of previous used values for calls ``/files/add`` and ``/chunk/complete``


**Full Changelog**: https://github.com/Activer007/SupaShare/compare/v1.9.2...v1.9.3


v1.9.2 (2024-09-30)
^^^^^^^^^^^^^^^^^^^

Changelog
"""""""""

* Added preview meta-data, enabling preview for services like WhatsApp
* Added hotlink support for avif and apng format
* Fixed headers not set when proxying S3 storage, resulting in incorrect filename and not forcing download `#199 <https://github.com/Activer007/SupaShare/issues/199>`__

Upgrading
"""""""""

* If running an older version than 1.9.2 please check the  `1.9.1 changelog <https://github.com/Activer007/SupaShare/releases/tag/v1.9.1>`__ for upgrading and breaking changes


**Full Changelog**: https://github.com/Activer007/SupaShare/compare/v1.9.1...v1.9.2


v1.9.1 (2024-07-31)
^^^^^^^^^^^^^^^^^^^

Changelog
"""""""""

* Fixed processing/uploading status not showing after upload `#193 <https://github.com/Activer007/SupaShare/issues/193>`__
* Fixed crash when OIDC returns nil for groups `#198 <https://github.com/Activer007/SupaShare/issues/198>`__
* Fixed crash after running setup and changing encryption `#197 <https://github.com/Activer007/SupaShare/issues/197>`__
* Changed versioning of css/js files to prevent caching of old versions `#195 <https://github.com/Activer007/SupaShare/issues/195>`__
* Other minor changes

Breaking changes
""""""""""""""""

If you are using a custom theme, make sure that you change the CSS and JS filenames. Instead of e.g. ``main.min.css``, the files are versioned now to include the version number in the filename, in this example the filename would be ``main.min.5.css``

Upgrading
"""""""""

* If running an older version than 1.9.0, please check the  `1.9.0 changelog <https://github.com/Activer007/SupaShare/releases/tag/v1.9.0>`__ for upgrading and breaking changes


**Full Changelog**: https://github.com/Activer007/SupaShare/compare/v1.9.0...v1.9.1


v1.9.0 (2024-07-15)
^^^^^^^^^^^^^^^^^^^

Changelog
"""""""""

* Fixed upload speeds being very low in some cases `#162 <https://github.com/Activer007/SupaShare/issues/162>`__
* Fixed Docker image having the incorrect timezone `#169 <https://github.com/Activer007/SupaShare/issues/169>`__
* Added Redis support. If you want to use Redis instead of SQLite, re-run the setup to change your database type. Refer to the `documentation <https://gokapi.readthedocs.io/en/stable/advanced.html#databases>`__ on how to migrate your data to a different database
* Database location can now be changed with the setup
* Fixed QR code not having decryption key when end-to-end encryption was enabled 
* Added option to display filenames in URL `#171 <https://github.com/Activer007/SupaShare/issues/171>`__
* Added makefile for development
* Replaced SSE library with more efficient code
* Fixed ``go generate`` not working on Windows, thanks @Kwonunn 
* Gokapi version number will not be displayed on public pages anymore 
* Added ``windows/arm64`` target

Breaking Changes
""""""""""""""""

* **API:** The output for the schema ``File`` has changed. The base URL was removed and now the complete URL for to download or hotlink the file is added. The additional key ``IncludeFilename`` indicates if the URLs contain the filename.
* **Configuration:** Env variable ``GOKAPI_DB_NAME`` deprecated. On first start the database location will be saved as an URL string to the configuration file. For automatic deployment ``GOKAPI_DATABASE_URL`` can also be used


Upgrading
"""""""""

* Configuration file needs to be writable
* If running an older version than 1.8.0, please upgrade to 1.8.4 first and check the  `1.8.0 changelog <https://github.com/Activer007/SupaShare/releases/tag/v1.8.0>`__ for upgrading and breaking changes


**Full Changelog**: https://github.com/Activer007/SupaShare/compare/v1.8.4...v1.9.0


v1.8.4 (2024-05-29)
^^^^^^^^^^^^^^^^^^^

Changelog
"""""""""

* Gokapi runs as root in Docker container by default (this was changed in 1.8.3). To run it as unprivileged user, set environment variable ``DOCKER_NONROOT`` to true.
* Removed logging of errors when a user unexpectedly closed download or upload connection

Upgrading
"""""""""

* You might need to change permissions on the docker volumes, if you want the content to be readable by the host user. (Only applicable if you were running 1.8.3 before)
* **Important**: If you have used the old Keycloak example for configuration, please make sure that it is configure properly, as with the old example unauthorised access might have been possible! `Documentation: Creating scopes for groups <https://gokapi.readthedocs.io/en/stable/examples.html#addding-a-scope-for-exposing-groups-optional>`__

If you are running a version <1.8.0, please see the `1.8.0 changelog <https://github.com/Activer007/SupaShare/releases/tag/v1.8.0>`__ for upgrading and breaking changes


**Full Changelog**: https://github.com/Activer007/SupaShare/compare/v1.8.3...v1.8.4


v1.8.3 (2024-05-27)
^^^^^^^^^^^^^^^^^^^

Changelog
"""""""""

* Fixed Keycloak documentation. **Important:** If you have used the old example for configuration, please make sure that it is configure properly, as with the old example unauthorised access might have been possible! `Documentation: Creating scopes for groups <https://gokapi.readthedocs.io/en/stable/examples.html#addding-a-scope-for-exposing-groups-optional>`__
* The binary will no longer be run as root in the Docker image. **Breaking change:** If you want to reconfigure Gokapi, the argument to pass to Docker is now a different one: `Documentation <https://gokapi.readthedocs.io/en/stable/setup.html#changing-configuration>`__
* If salts are empty, new ones will now be generated on startup. This is to aid `automatic deployment <https://gokapi.readthedocs.io/en/stable/advanced.html#automatic-deployment>`__
* A new admin password can be set with ``--deployment-password newPassword``, but this should only be used for automatic deployment
* Env variable ``GOKAPI_LOG_STDOUT`` added, which also outputs all log entries to the terminal
* Display error message, if a reverse proxy does not allow file upload, or has been set to accept a too low file size
* Added header, so that nginx does not cache SSE
* Cloud storage file downloads can now be proxied through Gokapi, e.g. if the storage server is on an internal network
* Fixed a bug, where the option "Always save images locally" reverted back to default when re-running setup
* Updated documentation

Upgrading
"""""""""

If you are running a version <1.8.0, please see the `1.8.0 changelog <https://github.com/Activer007/SupaShare/releases/tag/v1.8.0>`__ for upgrading and breaking changes


**Full Changelog**: https://github.com/Activer007/SupaShare/compare/v1.8.2...v1.8.3


v1.8.2 (2024-04-20)
^^^^^^^^^^^^^^^^^^^

Changelog
"""""""""

* Fixed that trailing slash was removed from OIDC provider URL: Thanks @JeroenoBoy 
* S3 credentials are not shown in setup anymore, if they are provided through environment variables
* Added parameter to install Gokapi as a systemd service: Thanks @masoncfrancis
* Fixed typos: Thanks @Phaeton 
* Updated Go version to 1.22

Upgrading
"""""""""

If you are running a version <1.8.0, please see the `1.8.0 changelog <https://github.com/Activer007/SupaShare/releases/tag/v1.8.0>`__ for upgrading and breaking changes

**Full Changelog**: https://github.com/Activer007/SupaShare/compare/v1.8.1...v1.8.2


v1.8.1 (2024-02-07)
^^^^^^^^^^^^^^^^^^^

Changelog
"""""""""

* Reworked OIDC authentication, added support for Groups, use consent instead of select_account, better error handling
* Added wildcard support for OIDC groups and users
* Fixed crash on client timeout `#125 <https://github.com/Activer007/SupaShare/issues/125>`__
* Added /auth/create API endpoint for creating API keys
* Minor changes and fixes

Upgrading
"""""""""

If you are running a version <1.8.0, please see the `1.8.0 changelog <https://github.com/Activer007/SupaShare/releases/tag/v1.8.0>`__ for upgrading and breaking changes



v1.8.0 (2023-12-09)
^^^^^^^^^^^^^^^^^^^

.. warning::
     Make sure that you have a backup of all data. It is not possible to downgrade afterwards.

With this release, the old key-value database was changed to sqlite3. Please backup all Gokapi data before installing this release. On first start, the old database will be migrated and all users will be logged out. If you experience any problems, please open an issue and let us know!


Changelog
"""""""""

* Parameters of already uploaded files can be edited now
* Added permission model for API tokens
* Added ``/auth/modify`` and ``/files/modify API`` endpoint
* Fixed "Powered by Gokapi" URL not clickable
* Fixed the ASCII logo `#108 <https://github.com/Activer007/SupaShare/issues/108>`__ Thanks to @Kwonunn
* Improved UI
* Fixed minor bugs
* Updated dependencies
* Updated documentation

Breaking Changes
""""""""""""""""

* Dropped Windows 32bit support
* Only 4,000 parallel requests that are writing to the database are supported now, any requests above that limit may be rejected. Up to 500,000 parallel reading requests were tested.
* According to the documentation, the ``GOKAPI_DATA_DIR`` environment variable should be persistent, however that was not the case. Now the data directory that was set on first start will be used. If you were using ``GOKAPI_DATA_DIR`` after the first start, make sure that the data directory is the one found in your config file.
* By default, IP addresses of clients downloading files are not saved anymore to comply with GDPR. This can be enabled by re-running the setup
* Existing API keys will be granted all API permissions except ``MODIFY_API``, therefore cannot use ``/auth/friendlyname`` without having the permission granted first
* The undocumented ``GOKAPI_FILE_DB`` environment variable was removed
* Removed optional application for reading database content






v1.7.2 (2023-05-13)
^^^^^^^^^^^^^^^^^^^

Changelog
"""""""""
* Added option to change the name in the setup
* The filename is now shown in the title for downloads
* SessionStorage is used instead of localStorage for e2e decryption
* Replaced expiry image with dynamic SVG


**Full Changelog**: https://github.com/Activer007/SupaShare/compare/v1.7.1...v1.7.2


v1.7.1 (2023-04-14)
^^^^^^^^^^^^^^^^^^^

Changelog
"""""""""
* Fixed Gokapi not able to upload when running on a Windows system `#95 <https://github.com/Activer007/SupaShare/issues/95>`__
* Improved Upload UI
* Added healthcheck for docker by @Jisagi in `#89 <https://github.com/Activer007/SupaShare/pull/89>`__
* Fixed upload counter not updating after upload `#92 <https://github.com/Activer007/SupaShare/issues/92>`__
* Fixed hotlink generation on files that required client-side decryption
* Replaced go:generate code with native Go
* Min Go version now 1.20
* Updated dependencies
* A lot of refactoring, minor changes
* Fixed background not loading in 1.7.0 (unpublished release) `#101 <https://github.com/Activer007/SupaShare/issues/101>`__


**Full Changelog**: https://github.com/Activer007/SupaShare/compare/v1.6.2...v1.7.1


v1.6.2 (2023-02-13)
^^^^^^^^^^^^^^^^^^^

Changelog
"""""""""

* Fixed timeout if a large file was uploaded to the cloud `#81 <https://github.com/Activer007/SupaShare/issues/81>`__
* File overview is now sortable and searchable
* Added log viewer
* Updated Go to 1.20
* Other minor changes and fixes

**Full Changelog**: https://github.com/Activer007/SupaShare/compare/v1.6.1..v1.6.2


v1.6.1 (2022-08-17)
^^^^^^^^^^^^^^^^^^^

Changelog
"""""""""

* Fixed bug that prevented running setup with docker

**Full Changelog**: https://github.com/Activer007/SupaShare/compare/v1.6.0...v1.6.1


v1.6.0 (2022-08-17)
^^^^^^^^^^^^^^^^^^^

Changelog
"""""""""

* Use chunked uploads instead of single upload `#68 <https://github.com/Activer007/SupaShare/issues/68>`__
* Add end-to-end encryption `#71 <https://github.com/Activer007/SupaShare/issues/71>`__
* Fixed hotlink not being generated for uploads through API with unlimited storage time
* Added arm64 to Docker latest image
* Added API call to duplicate existing files
* Fixed bug where encrypted files could not be downloaded after rerunning setup 
* Port selection is now disabled when running setup with docker
* Added timeout for AWS if endpoint is invalid
* Added flag to disable CORS check on startup
* Service worker for insecure connections is now hosted on Github
* "Noaws" version is not included as binary build anymore, but can be generated manually

Breaking Changes
""""""""""""""""
* API output for fileuploads are less verbose and have changed parameters, please see updated OpenApi documentation
* If you disabled authentication, the following endpoints need to be secured:
  * /admin
  * /apiDelete
  * /apiKeys
  * /apiNew
  * /delete
  * /e2eInfo
  * /e2eSetup
  * /uploadChunk
  * /uploadComplete

Upgrading
"""""""""

* Minimum version for upgrading is 1.5
* Please make a backup before upgrading.
* Remove any custom templates or custom static files 
* Optionally run the server with the parameter ``--reconfigure`` to try out the new features.

Please report any issues you have with this release!

**Full Changelog**: https://github.com/Activer007/SupaShare/compare/v1.5.2...v1.6.0


v1.5.2 (2022-06-08)
^^^^^^^^^^^^^^^^^^^

Changelog
"""""""""

* Added ARMv8 (ARM64) to Docker image
* Added option to always store images locally in order to support hotlink for encrypted files
* Fixed crash when remote files exist but system was changed to local files after running ``--reconfigure``
* Added warning if incorrect CORS setting are set for AWS bucket
* Added button in setup to test AWS credentials
* Added more build infos to ``--version`` output
* Added download counter
* Added flags for port, config and data location, better flag usage overview
* Fixed that a file was reuploaded to AWS, even if it already existed
* Fixed error image for hotlinks not displaying if ``nosniff`` is enforced
* Fixed that two text files were created when pasting text
* Fixed docker image in documentation @emanuelduss

**Full Changelog**: https://github.com/Activer007/SupaShare/compare/v1.5.1...v1.5.2


v1.5.1 (2022-03-10)
^^^^^^^^^^^^^^^^^^^

Changelog
"""""""""

* Fixed that selection of remote storage was not available during intitial setup `#50 <https://github.com/Activer007/SupaShare/issues/50>`__
* Fixed that "bind to localhost" could be selected on docker image during initial setup
* Fixed that with Level 1 encryption remote files were encrypted as well
* If Gokapi is hosted under a https URL, the serviceworker for remote decryption is now included, which fixes that Firefox users with restrictive settings could not download encrypted files from remote storage `#49 <https://github.com/Activer007/SupaShare/issues/49>`__
* Design improvements by @mraif13 `#51 <https://github.com/Activer007/SupaShare/issues/51>`__


**Full Changelog**: https://github.com/Activer007/SupaShare/compare/v1.5.0...v1.5.1


v1.5.0 (2022-03-08)
^^^^^^^^^^^^^^^^^^^

**This release contains major changes, please read carefully**

Upgrading
"""""""""

* Minimum version for upgrading is 1.3
* Please make a backup before upgrading.
* Remove any custom templates or custom static files 
* Optionally run the server with the parameter ``--reconfigure`` to try out the new features.

Changelog
"""""""""

* Encryption support for local and remote files
* Additional authentication methods: Header-Auth, OIDC and Reverse Proxy
* Option to allow unlimited downloads of files
* The configuration file has been partly replaced with a database. After the first start, the configuration file may be read-only
* A web-based setup instead of command line

Please report any issues you have with this release! Especially if you are using the full encryption mode with S3, we are very happy about any feedback.

**Full Changelog**: https://github.com/Activer007/SupaShare/compare/v1.3.1...v1.5.0


v1.3.1 (2021-07-03)
^^^^^^^^^^^^^^^^^^^

Changelog
"""""""""

* Default upload limit is now 100GB and can be changed with environment variables on first start
* Fixed upload not working when using suburl on webserver for Gokapi
* Added log file
* Minor performance increase


v1.3.0 (2021-05-17)
^^^^^^^^^^^^^^^^^^^

Upgrading
"""""""""

* If you would like to use native SSL, please pass the environment variable ``GOKAPI_USE_SSL`` on first start after the update or manually edit the configuration file
* AWS S3 and Backblaze B2 can now be used instead of local storage! Please refer to the `documentation <https://gokapi.readthedocs.io/en/latest/setup.html#cloudstorage-setup>`__ on how to set it up.

Changelog
"""""""""

* Added cloudstorage support (AWS S3 / Backblaze B2)
* After changing password, all sessions will be logged out
* Fixed terminal input on Windows
* Added SSL support
* Documentation now hosted on ReadTheDocs

Different release versions
""""""""""""""""""""""""""

We now offer either a ``full`` and a ``noaws`` version. The ``full`` version contains open-source code from Amazon for connecting to their API, however also significantly increases the final size (around 35-40%). In the ``noaws`` version you can only store files on your local storage.


v1.2.0 (2021-05-07)
^^^^^^^^^^^^^^^^^^^

Changelog
"""""""""

* Fixed Docker images
* Added API
* Added header to prevent caching by browser / proxy
* Fixed upload timeout
* Added timeouts for server
* Added header to show download progress
* Prevent data races
* Cleanup routine does not delete files anymore while they are being downloaded
* Fixed that env ``LENGTH_ID`` was being ignored
* Show message if docker container is run on initial setup without ``-it``
* A lot of refactoring and minor improvements / bug fixes


v1.1.3 (2021-04-07)
^^^^^^^^^^^^^^^^^^^

Changelog
"""""""""

* Fixed bug where salts were not used anymore for password hashing
* Added hotlinking for image files
* Added logout button

Breaking Changes
""""""""""""""""

A developer version between v1.1.2  and v1.1.3 introduced a bug that prevented the usage of salts for hashing passwords! If you have only been using the regular releases, this notice does not apply to you.

If you created your admin account with a developer version of v1.1.2 or changed the password in a developer version of v1.1.2, you will need to run the following command: ``./gokapi --reset-pw``. You can enter the same password again. If you skip this step, you will be unable to login.

Files that have been password-protected with a developer version of v1.1.2 need to be uploaded again.


v1.1.2 (2021-04-03)
^^^^^^^^^^^^^^^^^^^

Changelog
"""""""""

* Added support for env variables, major refactoring
* Configurations like length of the ID or salts can be changed with env variables now
* Fixed minor bugs, minor enhancements 


v1.1.0 (2021-03-18)
^^^^^^^^^^^^^^^^^^^

Changelog
"""""""""

* Added option to password protect uploads
* Added ability to paste images into admin upload


v1.0.1 (2021-03-12)
^^^^^^^^^^^^^^^^^^^

Changelog
"""""""""

* Increased security of generated download IDs


v1.0 (2021-03-12)
^^^^^^^^^^^^^^^^^

Initial release


