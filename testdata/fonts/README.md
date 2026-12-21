# Reference fonts

Run `bash testdata/fonts/check.sh` from the repository root on Linux with curl, sha256sum and jq. The job uses the exact [DalGona font builds and checksum record](https://github.com/gosuda/DalGona/tree/4859dc27cc62ea4d523425d33e984979ce1d8702/internal/dalgona/gui/platform/fontfaces). A digest mismatch, a missing test or a skip fails this job. Local `just check` still works offline with fixture fonts.

Each face uses the SIL Open Font License 1.1. The pinned files identify the exact versions of the two static text faces.

| File | Build | License source |
| --- | --- | --- |
| STIXTwoMath-Regular.otf | 2.13 b171 | [STIX Fonts](https://github.com/stipub/stixfonts/tree/v2.13b171) |
| HankenGrotesk-400.ttf | DalGona 4859dc27, weight 400 | [Hanken Grotesk OFL](https://github.com/gosuda/DalGona/blob/4859dc27cc62ea4d523425d33e984979ce1d8702/web/static/licenses/hanken-grotesk-OFL.txt) |
| Pretendard-400.otf | DalGona 4859dc27, weight 400 | [Pretendard OFL](https://github.com/gosuda/DalGona/blob/4859dc27cc62ea4d523425d33e984979ce1d8702/web/static/licenses/pretendard-OFL.txt) |

Update the revision, licenses and digests together. Review the expected glyph IDs and advances before accepting a new build.
