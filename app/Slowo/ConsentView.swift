import SwiftUI

/// Says what goes to which AI service, and gives the consent.
struct ConsentView: View {
    let profile: Profile

    @State private var working = false
    @State private var error: String?
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 20) {
                    Text("Aplikacja korzysta z AI, gdy dodajesz fiszki i sprawdzasz odpowiedzi.")
                    Label {
                        Text("Tekst: słowa, zdania i Twoje odpowiedzi wysyłamy do usługi Google Cloud Vertex AI w Unii Europejskiej.")
                    } icon: {
                        Image(systemName: "text.bubble")
                    }
                    Label {
                        Text("Do AI nie wysyłamy Twojego adresu e-mail ani hasła.")
                    } icon: {
                        Image(systemName: "lock")
                    }
                    Text("Zgodę możesz wycofać w każdej chwili w Ustawieniach. Bez zgody aplikacja działa bez AI: w nauce sprawdza tylko dokładne odpowiedzi.")
                        .foregroundStyle(.secondary)
                    if let error {
                        Text(error).foregroundStyle(.red)
                    }
                }
                .padding()
            }
            .groundBackground(mood: .neutral)
            .navigationTitle("Zgoda na AI")
            .safeAreaInset(edge: .bottom) {
                VStack(spacing: 10) {
                    Button { Task { await agree() } } label: {
                        Label("Zgadzam się", systemImage: "checkmark.seal.fill")
                    }
                    .buttonStyle(PrimaryButtonStyle())
                    .disabled(working)

                    Button("Nie teraz") { dismiss() }
                        .buttonStyle(SecondaryButtonStyle(tint: Theme.accent))
                }
                .padding()
            }
        }
    }

    private func agree() async {
        working = true
        defer { working = false }
        do {
            try await profile.giveConsent()
            dismiss()
        } catch {
            self.error = errorMessage(error)
        }
    }
}
