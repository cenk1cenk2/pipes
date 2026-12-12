# pipe-rust

Pipe for fetching, checking, testing and building Rust projects with cargo on CI/CD.

`pipe-rust [GLOBAL FLAGS] [COMMAND] [FLAGS]`

## Global Flags

**CLI**

| Flag / Environment | Description | Type | Default |
| --- | --- | --- | --- |
| `$LOG_LEVEL` | Define the log level for the application. | `string`<br/>`enum("panic", "fatal", "warn", "info", "debug", "trace")` | `"info"` |
| `$ENV_FILE` | Environment files to inject. | `string[]` |  |

## Commands

- [`pipe-rust install`](#pipe-rust-install)
- [`pipe-rust lint`](#pipe-rust-lint)
- [`pipe-rust test`](#pipe-rust-test)
- [`pipe-rust build`](#pipe-rust-build)
- [`pipe-rust publish`](#pipe-rust-publish)

### `pipe-rust install`

Fetch the locked dependencies of the project.

`pipe-rust install [FLAGS]`

#### Flags

**Install**

| Flag / Environment | Description | Type | Default |
| --- | --- | --- | --- |
| `$RUST_INSTALL_LOCKED` | Fail when the lockfile is out of date with the manifests. Otherwise cargo updates the lockfile while it fetches. | `bool` | `true` |
| `$RUST_INSTALL_ARGS` | Arguments to append to the fetch command. | `string` |  |

**Login**

| Flag / Environment | Description | Type | Default |
| --- | --- | --- | --- |
| `$RUST_LOGIN` | Cargo registries to login. A registry without a name is crates.io, and a named one is defined by its index unless the cargo configuration of the project already does. | `string`<br/>`format(json([]struct{ token: string, registry?: string, index?: string }))` |  |

**Setup**

| Flag / Environment | Description | Type | Default |
| --- | --- | --- | --- |
| `$RUST_CWD` | Working directory of the cargo package or workspace. | `string` | `"."` |
| `$RUST_CACHE` | Home directory of cargo, which holds the registry and the git checkouts. It stays apart from the .cargo directory of a project, whose configuration the cache would otherwise carry. Leave empty to use the environment defaults. | `string` | `"./.cargo-home/"` |
| `$RUST_TARGET_DIR` | Directory cargo writes the build artifacts to. Leave empty to use the target directory of the workspace. | `string` |  |

### `pipe-rust lint`

Check the formatting and run clippy on the project.

`pipe-rust lint [FLAGS]`

#### Flags

**Lint**

| Flag / Environment | Description | Type | Default |
| --- | --- | --- | --- |
| `$RUST_LINT_FORMAT` | Check the formatting of every package with rustfmt before running clippy. | `bool` | `true` |
| `$RUST_LINT_ARGS` | Arguments to append to the clippy command, which select what cargo checks. | `string` | `"--workspace --all-targets"` |
| `$RUST_LINT_CLIPPY_ARGS` | Arguments to pass to clippy itself after the separator, which set the lint levels. | `string` | `"-D warnings"` |

<details>
<summary>Login</summary>

| Flag / Environment | Description | Type | Default |
| --- | --- | --- | --- |
| `$RUST_LOGIN` | Cargo registries to login. A registry without a name is crates.io, and a named one is defined by its index unless the cargo configuration of the project already does. | `string`<br/>`format(json([]struct{ token: string, registry?: string, index?: string }))` |  |

</details>

<details>
<summary>Setup</summary>

| Flag / Environment | Description | Type | Default |
| --- | --- | --- | --- |
| `$RUST_CWD` | Working directory of the cargo package or workspace. | `string` | `"."` |
| `$RUST_CACHE` | Home directory of cargo, which holds the registry and the git checkouts. It stays apart from the .cargo directory of a project, whose configuration the cache would otherwise carry. Leave empty to use the environment defaults. | `string` | `"./.cargo-home/"` |
| `$RUST_TARGET_DIR` | Directory cargo writes the build artifacts to. Leave empty to use the target directory of the workspace. | `string` |  |

</details>

### `pipe-rust test`

Run the tests of the project with cargo or nextest.

`pipe-rust test [FLAGS]`

#### Flags

<details>
<summary>Login</summary>

| Flag / Environment | Description | Type | Default |
| --- | --- | --- | --- |
| `$RUST_LOGIN` | Cargo registries to login. A registry without a name is crates.io, and a named one is defined by its index unless the cargo configuration of the project already does. | `string`<br/>`format(json([]struct{ token: string, registry?: string, index?: string }))` |  |

</details>

<details>
<summary>Setup</summary>

| Flag / Environment | Description | Type | Default |
| --- | --- | --- | --- |
| `$RUST_CWD` | Working directory of the cargo package or workspace. | `string` | `"."` |
| `$RUST_CACHE` | Home directory of cargo, which holds the registry and the git checkouts. It stays apart from the .cargo directory of a project, whose configuration the cache would otherwise carry. Leave empty to use the environment defaults. | `string` | `"./.cargo-home/"` |
| `$RUST_TARGET_DIR` | Directory cargo writes the build artifacts to. Leave empty to use the target directory of the workspace. | `string` |  |

</details>

**Test**

| Flag / Environment | Description | Type | Default |
| --- | --- | --- | --- |
| `$RUST_TEST_RUNNER` | Test runner for the test command. nextest runs every test in a process of its own and writes the JUnit report, but skips the doctests, which only the cargo runner runs. | `string`<br/>`format(enum("cargo", "nextest"))` | `"nextest"` |
| `$RUST_TEST_JUNIT` | JUnit report the nextest runner writes, relative to the working directory. A JUnit path in the nextest configuration of the project takes precedence. Leave empty to skip the JUnit report. | `string` | `"junit.xml"` |
| `$RUST_TEST_ARGS` | Arguments to append to the test command. | `string` | `"--workspace"` |

### `pipe-rust build`

Build the binaries of the project and copy them into the output directory.

`pipe-rust build [FLAGS]`

#### Flags

**Build**

| Flag / Environment | Description | Type | Default |
| --- | --- | --- | --- |
| `$RUST_BUILD_PROFILE` | Cargo profile to build with. | `string` | `"release"` |
| `$RUST_BUILD_PACKAGES` | Packages of the workspace to build. Leave empty to build the default members of the workspace. | `string[]` |  |
| `$RUST_BUILD_BINARIES` | Binaries to build. Leave empty to build every binary of the selected packages. | `string[]` |  |
| `$RUST_BUILD_ARGS` | Arguments to append to the build command. | `string` |  |
| `$RUST_BUILD_OUTPUT` | Directory the built binaries are copied to, relative to the working directory. | `string` | `"dist"` |

<details>
<summary>Login</summary>

| Flag / Environment | Description | Type | Default |
| --- | --- | --- | --- |
| `$RUST_LOGIN` | Cargo registries to login. A registry without a name is crates.io, and a named one is defined by its index unless the cargo configuration of the project already does. | `string`<br/>`format(json([]struct{ token: string, registry?: string, index?: string }))` |  |

</details>

<details>
<summary>Setup</summary>

| Flag / Environment | Description | Type | Default |
| --- | --- | --- | --- |
| `$RUST_CWD` | Working directory of the cargo package or workspace. | `string` | `"."` |
| `$RUST_CACHE` | Home directory of cargo, which holds the registry and the git checkouts. It stays apart from the .cargo directory of a project, whose configuration the cache would otherwise carry. Leave empty to use the environment defaults. | `string` | `"./.cargo-home/"` |
| `$RUST_TARGET_DIR` | Directory cargo writes the build artifacts to. Leave empty to use the target directory of the workspace. | `string` |  |

</details>

### `pipe-rust publish`

Publish the packages of the project to a cargo registry.

`pipe-rust publish [FLAGS]`

#### Flags

<details>
<summary>Login</summary>

| Flag / Environment | Description | Type | Default |
| --- | --- | --- | --- |
| `$RUST_LOGIN` | Cargo registries to login. A registry without a name is crates.io, and a named one is defined by its index unless the cargo configuration of the project already does. | `string`<br/>`format(json([]struct{ token: string, registry?: string, index?: string }))` |  |

</details>

**Publish**

| Flag / Environment | Description | Type | Default |
| --- | --- | --- | --- |
| `$RUST_PUBLISH_REGISTRY` | Name of the registry to publish to. Leave empty to publish to the registry each manifest names, or to crates.io. | `string` |  |
| `$RUST_PUBLISH_PACKAGES` | Packages of the workspace to publish. Leave empty to publish every member of the workspace that allows it. | `string[]` |  |
| `$RUST_PUBLISH_DRY_RUN` | Run every check of the publish without uploading anything. | `bool` | `false` |
| `$RUST_PUBLISH_ARGS` | Arguments to append to the publish command. | `string` | `"--locked"` |

<details>
<summary>Setup</summary>

| Flag / Environment | Description | Type | Default |
| --- | --- | --- | --- |
| `$RUST_CWD` | Working directory of the cargo package or workspace. | `string` | `"."` |
| `$RUST_CACHE` | Home directory of cargo, which holds the registry and the git checkouts. It stays apart from the .cargo directory of a project, whose configuration the cache would otherwise carry. Leave empty to use the environment defaults. | `string` | `"./.cargo-home/"` |
| `$RUST_TARGET_DIR` | Directory cargo writes the build artifacts to. Leave empty to use the target directory of the workspace. | `string` |  |

</details>
