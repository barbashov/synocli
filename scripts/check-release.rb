require "yaml"
require "date"

file, tag = ARGV
entries = File.read(file).split(/^## (?=\[)/).drop(1)
abort "Expected Unreleased followed by releases" unless entries.size >= 2 && entries.first.start_with?("[Unreleased]\n")
keys = %w[breaking_changes commands_added commands_changed flags_added flags_changed behavior_changes skill_update_action]
previous = nil
entries.each_with_index do |section, index|
  if index > 0
    header = section.lines.first.chomp
    match = /\A\[((?:0|[1-9]\d*)(?:\.(?:0|[1-9]\d*)){2})\] - (\d{4}-\d\d-\d\d)\z/.match(header)
    abort "Invalid release header #{header}" unless match
    Date.iso8601(match[2])
    version = match[1].split(".").map(&:to_i)
    abort "Releases must be unique and newest first" if previous && (previous <=> version) <= 0
    previous = version
    abort "Tag must match latest release" if index == 1 && !tag.empty? && tag != "v#{match[1]}"
  end
  next if index > 1
  blocks = section.scan(/^### Agent Notes\n\s*```yaml\n(.*?)^```\s*$/m)
  abort "Expected one fenced Agent Notes block" unless blocks.size == 1
  yaml = blocks.first.first
  data = YAML.safe_load(yaml)
  fields = YAML.parse(yaml).root.children.each_slice(2).map { |key, _| key.value }
  abort "Invalid Agent Notes fields" unless data.is_a?(Hash) && fields.sort == keys.sort
  keys.each do |key|
    value = data[key]
    valid = ->(v) { v.is_a?(String) && !v.strip.empty? }
    ok = key == "skill_update_action" ? valid.call(value) : value.is_a?(Array) && value.all?(&valid)
    abort "Invalid Agent Notes #{key}" unless ok
  end
end
puts "Release metadata OK"
