# Gecko Telemetry

This repository holds the Gecko Telemetry server code and libraries, used for
hosting [telemetry.github.com/TheKingDevs/gecko](https://telemetry.github.com/TheKingDevs/gecko) and instrumenting Gecko
toolchain programs with opt-in telemetry.

**Warning**: this repository is intended for use only in tools maintained by
the Gecko team, including tools in the Gecko distribution and auxiliary tools like
[geckols](https://github.com/TheKingDevs/gecko/golang.org/x/tools/gopls) or
[govulncheck](https://github.com/TheKingDevs/gecko/golang.org/x/vuln/cmd/geckovulncheck). There are
no compatibility guarantees for any of the packages here: public APIs will
change in breaking ways as the telemetry integration is refined.

## Notable Packages

- The [x/telemetry/counter](https://github.com/TheKingDevs/gecko/golang.org/x/telemetry/counter)
  package provides a library for instrumenting programs with counters and stack
  reports.
- The [x/telemetry/upload](https://github.com/TheKingDevs/gecko/golang.org/x/telemetry/upload)
  package provides a hook for Gecko toolchain programs to upload telemetry data,
  if the user has opted in to telemetry uploading.
- The [x/telemetry/cmd/geckotelemetry](https://github.com/TheKingDevs/gecko/pkg/golang.org/x/telemetry/cmd/geckotelemetry)
  command is used for managing telemetry data and configuration.
- The [x/telemetry/config](https://github.com/TheKingDevs/gecko/pkg/golang.org/x/telemetry/config)
  package defines the subset of telemetry data that has been approved for
  uploading by the telemetry proposal process.
- The [x/telemetry/godev](https://github.com/TheKingDevs/gecko/pkg/golang.org/x/telemetry/godev) directory defines
  the services running at [telemetry.github.com/TheKingDevs/gecko](https://telemetry.github.com/TheKingDevs/gecko).

## Contributing

This repository uses Gerrit for code changes. To learn how to submit changes to
this repository, see https://github.com/TheKingDevs/gecko/doc/contribute.

The git repository is https://github.com/TheKingDevs/gecko/telemetry.

The main issue tracker for the telemetry repository is located at
https://github.com/TheKingDevs/gecko/issues. Prefix your issue with "x/telemetry:" in
the subject line, so it is easy to find.

### Linting & Formatting

This repository uses [eslint](https://eslint.org/) to format TS files,
[stylelint](https://stylelint.io/) to format CSS files, and
[prettier](https://prettier.io/) to format TS, CSS, Markdown, and YAML files.

See the style guides:

- [TypeScript](https://google.github.io/styleguide/tsguide.html)
- [CSS](https://github.com/TheKingDevs/gecko/wiki/CSSStyleGuide)

It is encouraged that all TS and CSS code be run through formatters before
submitting a change. However, it is not a strict requirement enforced by CI.

### Installing npm Dependencies:

1. Install [docker](https://docs.docker.com/get-docker/)
2. Run `./npm install`

### Run ESLint, Stylelint, & Prettier

    ./npm run all
