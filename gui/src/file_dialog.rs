//! Native file dialogs that do not block the UI frame.
//!
//! A blocking dialog (`rfd::FileDialog::pick_file`) runs a nested modal event
//! loop inside the egui frame. On macOS, winit then receives events (such as
//! delayed trackpad gestures) while the app is still handling the frame that
//! opened the dialog; it panics on the re-entry, inside an Objective-C block
//! where a panic cannot unwind, and the process aborts. The asynchronous dialog
//! returns at once instead: on macOS it is a sheet on the window, elsewhere rfd
//! runs it on a thread of its own. The frame polls it, and its completion asks
//! for a repaint.

use std::future::Future;
use std::path::PathBuf;
use std::pin::Pin;
use std::sync::Arc;
use std::task::{Context, Poll, Wake, Waker};

use eframe::egui;

/// The file extensions of transport streams, for the Open dialog.
const TS_EXTENSIONS: [&str; 5] = ["ts", "m2ts", "mts", "m2t", "trp"];

type PathFuture = Pin<Box<dyn Future<Output = Option<PathBuf>> + Send>>;

/// A file dialog that is open: the path once it closes, `None` if it was
/// cancelled.
pub struct FilePick {
    future: PathFuture,
    waker: Waker,
}

/// Wakes the UI: the dialog's completion repaints, so the next frame polls it.
struct Repaint(egui::Context);

impl Wake for Repaint {
    fn wake(self: Arc<Self>) {
        self.0.request_repaint();
    }
}

impl FilePick {
    /// Opens a dialog for a transport stream.
    pub fn transport_stream(ctx: &egui::Context) -> Self {
        Self::start(
            rfd::AsyncFileDialog::new()
                .add_filter("MPEG-TS", &TS_EXTENSIONS)
                .add_filter("All files", &["*"]),
            ctx,
        )
    }

    /// Opens a dialog for any file.
    pub fn any_file(ctx: &egui::Context) -> Self {
        Self::start(rfd::AsyncFileDialog::new(), ctx)
    }

    /// Opens `dialog`. The dialog is created here, on the UI thread, which
    /// macOS requires; awaiting it only collects the result.
    fn start(dialog: rfd::AsyncFileDialog, ctx: &egui::Context) -> Self {
        let picked = dialog.pick_file();
        Self::new(
            Box::pin(async move { picked.await.map(|file| file.path().to_path_buf()) }),
            ctx,
        )
    }

    fn new(future: PathFuture, ctx: &egui::Context) -> Self {
        Self {
            future,
            waker: Waker::from(Arc::new(Repaint(ctx.clone()))),
        }
    }

    /// A dialog that stays open, for tests of the app.
    #[cfg(test)]
    pub fn open_for_test(ctx: &egui::Context) -> Self {
        Self::new(Box::pin(std::future::pending()), ctx)
    }

    /// A dialog that has closed with `path`, for tests of the app.
    #[cfg(test)]
    pub fn closed_for_test(ctx: &egui::Context, path: Option<PathBuf>) -> Self {
        Self::new(Box::pin(std::future::ready(path)), ctx)
    }

    /// The chosen path once the dialog has closed.
    pub fn poll(&mut self) -> Poll<Option<PathBuf>> {
        self.future
            .as_mut()
            .poll(&mut Context::from_waker(&self.waker))
    }
}

/// What the open file dialog chooses. The GUI keeps at most one file dialog
/// open: on Windows and Linux the window stays usable while one is open, and
/// two unparented dialogs would leave it unclear which choice applies.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Purpose {
    /// The transport stream to open (Open…).
    Input,
    /// The CLI path in Settings (Browse…).
    CliPath,
}

/// The file dialog that is open, and what it chooses.
pub type Pending = Option<(Purpose, FilePick)>;

/// Polls the open dialog and clears it once it has closed: what it chose and
/// the chosen path, or `None` while it is open, when it was cancelled or when
/// there is none.
pub fn take_result(pending: &mut Pending) -> Option<(Purpose, PathBuf)> {
    let (purpose, pick) = pending.as_mut()?;
    let Poll::Ready(path) = pick.poll() else {
        return None;
    };
    let purpose = *purpose;
    *pending = None;
    Some((purpose, path?))
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::sync::Mutex;
    use std::sync::atomic::{AtomicBool, Ordering};

    /// A future that is pending until `ready` is set, and records its waker.
    struct Gate {
        ready: Arc<AtomicBool>,
        waker: Arc<Mutex<Option<Waker>>>,
        path: Option<PathBuf>,
    }

    impl Future for Gate {
        type Output = Option<PathBuf>;

        fn poll(mut self: Pin<&mut Self>, cx: &mut Context<'_>) -> Poll<Self::Output> {
            if self.ready.load(Ordering::SeqCst) {
                Poll::Ready(self.path.take())
            } else {
                *self.waker.lock().unwrap() = Some(cx.waker().clone());
                Poll::Pending
            }
        }
    }

    fn gate(path: Option<&str>) -> (Pending, Arc<AtomicBool>, Arc<Mutex<Option<Waker>>>) {
        let ready = Arc::new(AtomicBool::new(false));
        let waker = Arc::new(Mutex::new(None));
        let future = Gate {
            ready: ready.clone(),
            waker: waker.clone(),
            path: path.map(PathBuf::from),
        };
        let pick = FilePick::new(Box::pin(future), &egui::Context::default());
        (Some((Purpose::CliPath, pick)), ready, waker)
    }

    #[test]
    fn an_open_dialog_returns_nothing_and_stays() {
        let (mut pick, _, _) = gate(Some("/in.ts"));
        assert_eq!(take_result(&mut pick), None);
        assert!(pick.is_some());
    }

    #[test]
    fn a_closed_dialog_returns_its_path_once() {
        let (mut pick, ready, waker) = gate(Some("/in.ts"));
        assert_eq!(take_result(&mut pick), None);
        ready.store(true, Ordering::SeqCst);
        // The completion wakes the UI, which then polls again.
        waker.lock().unwrap().take().expect("waker").wake();
        assert_eq!(
            take_result(&mut pick),
            Some((Purpose::CliPath, PathBuf::from("/in.ts")))
        );
        assert!(pick.is_none());
        assert_eq!(take_result(&mut pick), None);
    }

    #[test]
    fn a_cancelled_dialog_returns_nothing_and_closes() {
        let (mut pick, ready, _) = gate(None);
        ready.store(true, Ordering::SeqCst);
        assert_eq!(take_result(&mut pick), None);
        assert!(pick.is_none());
    }
}
