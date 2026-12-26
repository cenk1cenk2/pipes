## Pulumi preview report

### Metadata

| Field | Value |
| --- | --- |
| Stack | `default` |
| Job | `pulumi-preview` |
| Pulumi version | `v3.272.0` |
| Plan time | `20261023 20:34:18 UTC` |
| Plan schema version | `1` |

### Summary

| Action | Resources | Output properties |
| --- | ---: | ---: |
| `-/+ replace` | 1 | 0 |
| `- delete` | 3 | 0 |

Total planned actions: 4.

- `-/+ replace`: `gitlab:index/branchProtection:BranchProtection/branch-protection-265` (delete before create, retain on delete)
- `- delete`: `gitlab:index/project:Project/project-265` (retain on delete), `gitlab:index/projectHook:ProjectHook/linear-265`, `gitlab:index/tagProtection:TagProtection/tag-protection-265` (retain on delete)

### Resources

#### `-/+ replace` (1)

<details open>
<summary><code>-/+ replace</code> <code>gitlab:index/branchProtection:BranchProtection/branch-protection-265</code> (<code>urn:pulumi:default::gitlab::gitlab:index/branchProtection:BranchProtection::branch-protection-265</code>) (delete before create, retain on delete)</summary>

```diff
+ branch: "release"
```

</details>

#### `- delete` (3)

<details open>
<summary><code>- delete</code> <code>gitlab:index/project:Project/project-265</code> (<code>urn:pulumi:default::gitlab::gitlab:index/project:Project::project-265</code>) (retain on delete)</summary>

```diff
- name: "x"
```

</details>

<details open>
<summary><code>- delete</code> <code>gitlab:index/projectHook:ProjectHook/linear-265</code> (<code>urn:pulumi:default::gitlab::gitlab:index/projectHook:ProjectHook::linear-265</code>)</summary>

```diff
No attribute changes.
```

</details>

<details open>
<summary><code>- delete</code> <code>gitlab:index/tagProtection:TagProtection/tag-protection-265</code> (<code>urn:pulumi:default::gitlab::gitlab:index/tagProtection:TagProtection::tag-protection-265</code>) (retain on delete)</summary>

```diff
- name: "x"
```

</details>
