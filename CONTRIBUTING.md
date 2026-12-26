# Contributing

## Changelog

The changelog is managed by [changie](https://changie.dev). Every PR adds an entry (CI checks for one unless the PR has the `skip-changelog` label):

```
changie new
```

## Releasing

`main` only takes pull requests with a green `test` check.

1. Run the **Prepare release** workflow from the Actions tab. It batches the entries in `.changes/unreleased` into a new version (worked out from the change kinds, or the bump you pick), updates `CHANGELOG.md` and opens a `release/vX.Y.Z` PR.
2. Check the PR's changes, then choose **Approve workflows to run** in its merge box. GitHub holds CI on PRs that a workflow opens until someone with write access does this. If the button is missing, close and reopen the PR: that starts CI too.
3. When CI is green, merge the PR. That runs **Release**.
4. After the tests pass, **Release** waits for approval (**Review deployments** on the run). Then it tags the version and publishes a GitHub release with the notes. Don't create the tag by hand.

While the module is below v1, breaking changes bump the minor version.
