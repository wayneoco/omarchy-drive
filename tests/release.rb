# Exercise the actual workflow scripts, not a second implementation of SemVer.
require 'json'
require 'open3'
require 'tmpdir'
require 'yaml'

jobs = YAML.safe_load(File.read(File.join(__dir__, '../.github/workflows/release.yml'))).fetch('jobs')
validate = jobs.fetch('version').fetch('steps').find { |step| step['id'] == 'semver' }.fetch('run')
manifest = jobs.fetch('version').fetch('steps').find { |step| step['id'] == 'manifest' }.fetch('run')
steps = jobs.fetch('publish').fetch('steps')
publish = steps.find { |step| step['id'] == 'publish' }.fetch('run')
assets = %w[omarchy-drive-linux-amd64.tar.gz SHA256SUMS]
attest = steps.find_index { |step| step['uses']&.start_with?('actions/attest@') }
abort 'Require provenance before publication' unless attest && attest < steps.index { |step| step['id'] == 'publish' }
preflight = steps.index { |step| step['id'] == 'preflight' }
abort 'Check tag before attesting' unless preflight && preflight < attest
precheck = steps[preflight].fetch('run')
abort 'Missing release subject' unless steps[attest].dig('with', 'subject-path').split == assets

stable = %w[v0.0.0 1.2.3 v10.3.4+build-test 1.0.0+001]
preview = %w[v1.0.0-rc.1 v1.0.0-alpha+meta 2.5.3-0.3.7 1.0.0-01a v0.7.0-0 1.2.3--]
invalid = %w[latest v1.2 v01.2.3 1.02.3 1.0.03 v1.2.3-01 1.2.3-rc.00 1.2.3- 1.2.3+
             1.2.3+bad..meta v1.0.0! v1.2.3.4 1.2.3-rc_1 1.2.3-..2 release/1.2.3]

Dir.mktmpdir do |dir|
  # Only a fake gh is on PATH. No inherited token, repository checkout or network calls.
  plugin = File.join(dir, 'community.omarchy-drive')
  Dir.mkdir(plugin)
  file = File.join(plugin, 'manifest.json')
  jq = ENV.fetch('PATH').split(':').map { |path| File.expand_path('jq', path) }.find { |path| File.executable?(path) }
  abort 'Install jq to run release tests' unless jq
  File.symlink(jq, File.join(dir, 'jq'))
  gh = File.join(dir, 'gh')
  File.write(gh, <<~'BASH')
    #!/bin/bash
    case "$1 $2" in
      "api repos/example/drive/commits/refs/tags/$GITHUB_REF_NAME") echo "$TAG_COMMIT" ;;
      'release create') printf '%s\n' "$@" >> release-args ;;
      *) exit 2 ;;
    esac
  BASH
  File.chmod(0o700, gh)
  output = File.join(dir, 'outputs')
  args = File.join(dir, 'release-args')
  env = {'PATH' => dir, 'GITHUB_OUTPUT' => output, 'GITHUB_REPOSITORY' => 'example/drive',
         'GITHUB_SHA' => 'tested', 'TAG_COMMIT' => 'tested'}
  run = lambda do |script, overrides = {}|
    Open3.capture2e(env.merge(overrides), '/bin/bash', '-eo', 'pipefail', '-c', script,
                    unsetenv_others: true, chdir: dir)
  end

  (stable + preview + invalid).each do |tag|
    env['GITHUB_REF_NAME'] = tag
    File.write(output, '')
    log, status = run.call(validate)
    abort "Validation failed for #{tag}: #{log}" unless status.success?
    prerelease = preview.include?(tag).to_s
    expected = invalid.include?(tag) ? [] : ['valid=true', "prerelease=#{prerelease}"]
    abort "Incorrect classification: #{tag}" unless File.readlines(output, chomp: true) == expected
    next if expected.empty?

    core = tag.delete_prefix('v').split(/[-+]/).first
    File.write(file, JSON.generate(version: core))
    log, status = run.call(manifest)
    abort "Matching version rejected for #{tag}: #{log}" unless status.success?
    ["#{core}.1", "#{core}\n", nil, 123].each do |wrong|
      File.write(file, JSON.generate(version: wrong))
      _, status = run.call(manifest)
      abort "Manifest mismatch accepted for #{tag}" if status.success?
    end
    File.delete(file)
    _, status = run.call(manifest)
    abort 'Missing manifest accepted' if status.success?
    _, status = run.call(precheck)
    abort 'Matching tag rejected before attestation' unless status.success?
    log, status = run.call(precheck, 'TAG_COMMIT' => 'moved')
    abort 'Moved tag reached attestation' if status.success? || !log.include?('no longer points')
    env['PRERELEASE'] = prerelease
    log, status = run.call(publish)
    abort "Publication failed for #{tag}: #{log}" unless status.success?
    flags = %W[release create #{tag} --repo example/drive --verify-tag --generate-notes --title #{tag}]
    flags << '--prerelease' if preview.include?(tag)
    flags.concat(assets)
    abort "Incorrect release arguments: #{tag}" unless File.readlines(args, chomp: true) == flags
    File.delete(args)

    log, status = run.call(publish, 'TAG_COMMIT' => 'moved')
    abort "Moved tag not rejected: #{tag}" if status.success? || File.exist?(args) || !log.include?('no longer points')
  end
end
puts 'Release checks passed: stable, prerelease, invalid and moved tags, manifest matching.'
