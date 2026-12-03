import SwiftUI

/// Rename sheet for a team or role in the Teams sidebar.
struct HeraRenameSheet: View {
    let target: HeraRenameTarget

    @Environment(AppState.self) private var app
    @Environment(\.dismiss) private var dismiss

    @State private var name: String

    init(target: HeraRenameTarget) {
        self.target = target
        _name = State(initialValue: target.currentName)
    }

    private var trimmedName: String {
        name.trimmingCharacters(in: .whitespacesAndNewlines)
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            Text("Rename \(target.noun)")
                .font(.title3.bold())

            TextField("Name", text: $name)
                .textFieldStyle(.roundedBorder)
                .onSubmit(submit)

            HStack {
                Spacer()
                Button("Cancel") { dismiss() }
                    .keyboardShortcut(.cancelAction)
                Button("Rename") { submit() }
                    .keyboardShortcut(.defaultAction)
                    .disabled(trimmedName.isEmpty || trimmedName.count > 100)
            }
        }
        .padding(20)
        .frame(width: 360)
    }

    private func submit() {
        guard !trimmedName.isEmpty, trimmedName.count <= 100 else { return }
        let newName = trimmedName
        let target = target
        dismiss()
        _Concurrency.Task { await app.renameHera(target, to: newName) }
    }
}
