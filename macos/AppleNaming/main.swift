import Foundation
import FoundationModels

// Standalone CLI, not part of Argus.app: the Go daemon and TUI also use it.
@main
enum ArgusAppleNaming {
    static func main() async {
        let model = SystemLanguageModel.default
        guard model.availability == .available else { exit(69) }

        // Wire format: one line of instructions, then the task description.
        // The caller bounds the input and validates the output.
        let data = FileHandle.standardInput.readDataToEndOfFile()
        guard let input = String(data: data, encoding: .utf8),
              let separator = input.firstIndex(of: "\n") else { exit(64) }
        let instructions = String(input[..<separator])
        let description = String(input[input.index(after: separator)...])
        do {
            let session = LanguageModelSession(model: model, instructions: instructions)
            let response = try await session.respond(
                to: description, options: GenerationOptions(temperature: 0, maximumResponseTokens: 40))
            print(response.content)
        } catch {
            // Do not emit an error description that can contain prompt text.
            exit(1)
        }
    }
}
