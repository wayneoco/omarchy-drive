# Check repository-relative Markdown links and screenshot sources offline.
# These guides use inline links and simple ATX headings with unique anchors.
root = File.expand_path('..', __dir__)
Dir.chdir(root) do
  files = ['README.md', *Dir['docs/**/*.md']]
  files << 'CONTRIBUTING.md' if File.file?('CONTRIBUTING.md')
  files << 'SECURITY.md' if File.file?('SECURITY.md')
  anchors = files.to_h do |file|
    headings = File.read(file).scan(/^\#{1,6} (.+)$/).flatten
    [file, headings.map { |h| h.downcase.gsub(/[^[:alnum:] _-]/, '').tr(' ', '-') }]
  end

  count = 0
  files.each do |file|
    File.foreach(file).with_index(1) do |line, number|
      line.scan(/(?:\]\(|<img\s+src=")([^\s")]+)/).flatten.each do |link|
        next if link.match?(/\A(?:https?:|mailto:)/)
        path, fragment = link.split('#', 2)
        target = path.empty? ? File.join(root, file) : File.expand_path(path, File.dirname(file))
        relative = target.delete_prefix(root + '/')
        unless target.start_with?(root + '/') && File.exist?(target) &&
               (!fragment || anchors.fetch(relative, []).include?(fragment))
          abort "#{file}:#{number}: broken local link: #{link}"
        end
        count += 1
      end
    end
  end
  puts "Checked #{count} local links across #{files.size} guides."
end
