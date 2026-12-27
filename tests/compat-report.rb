# Only the separate default-branch reporting job has permission to write issues.
require 'json'
require 'open3'

module Compatibility
  TARGETS = {'rclone' => 'Latest stable rclone', 'modules' => 'Latest Go modules', 'arch' => 'Rolling Arch Linux'}.freeze

  def self.update(target, result, issues, run)
    name = TARGETS.fetch(target)
    marker = "<!-- omarchy-drive:compatibility:#{target} -->"
    issue = issues.find do |item|
      !item.key?('pull_request') && item.dig('user', 'login') == 'github-actions[bot]' &&
        item['body'].to_s.lines.first.to_s.chomp == marker
    end
    # Do not treat package fetch failures, unavailable runners or cancellations
    # as regressions. A failed setup must never close an existing report either.
    check = result.dig('outputs', 'check')
    unless %w[success failure].include?(check) && result['result'] == check
      puts "#{name}: inconclusive; inspect setup or runner logs."
      return
    end
    return if check == 'success' && (!issue || issue['state'] != 'open')
    return if issue && issue['state_reason'] == 'not_planned'

    # Versions are untrusted test-job output. Do not copy logs or markup into issues.
    version = result.dig('outputs', 'version').to_s.gsub(/[^a-zA-Z0-9.,;: +_\/-]/, '')[0, 250]
    version = 'not recorded' if version.empty?
    title = "[Compatibility] #{name}"
    body = "#{marker}\n#{name} failed its compatibility tests. This is not yet a confirmed upstream regression.\n\n" \
           "Tested: `#{version}`\n\n[Latest failing run](#{run}). Compare with the pinned CI checks before changing any dependency."
    if check == 'success'
      yield 'POST', "/#{issue.fetch('number')}/comments", {body: "Recovered with `#{version}`. [Passing run](#{run})."}
      yield 'PATCH', "/#{issue.fetch('number')}", {state: 'closed', state_reason: 'completed'}
    elsif issue
      yield 'PATCH', "/#{issue.fetch('number')}", {body: body, state: 'open'}
    else
      yield 'POST', '', {title: title, body: body}
    end
  end
end

if $PROGRAM_NAME == __FILE__
  repo = ENV.fetch('GITHUB_REPOSITORY')
  endpoint = "repos/#{repo}/issues"
  run = "https://github.com/#{repo}/actions/runs/#{Integer(ENV.fetch('GITHUB_RUN_ID'))}"
  results = JSON.parse(ENV.fetch('RESULTS'))
  raw, status = Open3.capture2('gh', 'api', '--paginate', '--slurp', "#{endpoint}?state=all&creator=github-actions%5Bbot%5D&per_page=100")
  abort 'Unable to check existing reports; not creating duplicates.' unless status.success?
  issues = JSON.parse(raw).flatten(1)
  Compatibility::TARGETS.each_key do |target|
    Compatibility.update(target, results.fetch(target), issues, run) do |method, suffix, fields|
      _, status = Open3.capture2('gh', 'api', '--silent', '-X', method, endpoint + suffix, '--input', '-', stdin_data: JSON.generate(fields))
      abort "Could not update report for #{target}" unless status.success?
    end
  end
end
